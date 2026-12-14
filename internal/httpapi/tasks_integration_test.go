package httpapi_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// These tests drive task CRUD, list pagination and scoping, and workflow
// operations through the HTTP API, on the server and fixtures of the
// authorization matrix (see authorization_integration_test.go).

type apiTask struct {
	ID          int64  `json:"id"`
	BoardID     int64  `json:"board_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Priority    string `json:"priority"`
	StatusID    int64  `json:"status_id"`
	Position    int64  `json:"position"`
	Assignee    *struct {
		ID string `json:"id"`
	} `json:"assignee"`
	DueDate *string `json:"due_date"`
	Labels  []struct {
		ID int64 `json:"id"`
	} `json:"labels"`
}

type apiTaskList struct {
	Items  []apiTask `json:"items"`
	Total  int       `json:"total"`
	Limit  int       `json:"limit"`
	Offset int       `json:"offset"`
}

type apiStatus struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	Position  int    `json:"position"`
	IsInitial bool   `json:"is_initial"`
	IsFinal   bool   `json:"is_final"`
	TaskCount int    `json:"task_count"`
}

func (e *authzEnv) getTask(role string, id int64) apiTask {
	e.t.Helper()
	var got apiTask
	e.must(role, http.MethodGet, fmt.Sprintf("/tasks/%d", id), nil, http.StatusOK, &got)
	return got
}

func (e *authzEnv) createTask(role string, fields map[string]any) apiTask {
	e.t.Helper()
	var got apiTask
	e.must(role, http.MethodPost, "/tasks", fields, http.StatusCreated, &got)
	return got
}

func (e *authzEnv) listStatuses(boardID int64) []apiStatus {
	e.t.Helper()
	var list struct {
		Items []apiStatus `json:"items"`
	}
	e.must(roleOwner, http.MethodGet, fmt.Sprintf("/boards/%d/statuses", boardID), nil, http.StatusOK, &list)
	return list.Items
}

// expectStatus sends a request and fails the test unless the response has
// the wanted status code.
func (e *authzEnv) expectStatus(role, method, path string, body any, want int) {
	e.t.Helper()
	if status, data := e.do(role, method, path, body); status != want {
		e.t.Errorf("%s %s as %s: status %d, want %d: %s", method, path, role, status, want, data)
	}
}

func ids(tasks []apiTask) []int64 {
	result := make([]int64, 0, len(tasks))
	for _, item := range tasks {
		result = append(result, item.ID)
	}
	return result
}

func TestTaskCRUDThroughAPI(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()

	created := env.createTask(roleEditor, map[string]any{
		"board_id":    f.BoardID,
		"status_id":   f.ExtraStatus,
		"name":        "  Write docs  ",
		"description": `<p>See <a href="javascript:alert(1)">this</a></p><script>alert(1)</script>`,
		"priority":    "high",
		"assignee_id": env.userIDs[roleOwner],
		"due_date":    "2027-01-15",
		"label_ids":   []int64{f.LabelID},
	})
	check := func(stage string, got apiTask) {
		t.Helper()
		if got.ID != created.ID || got.BoardID != f.BoardID || got.Name != "Write docs" ||
			got.Priority != "high" || got.StatusID != f.ExtraStatus {
			t.Errorf("%s: task = %+v", stage, got)
		}
		if strings.Contains(got.Description, "script") || strings.Contains(got.Description, "javascript:") {
			t.Errorf("%s: description %q is not sanitized", stage, got.Description)
		}
		if got.Assignee == nil || got.Assignee.ID != env.userIDs[roleOwner] {
			t.Errorf("%s: assignee = %+v, want the owner", stage, got.Assignee)
		}
		if got.DueDate == nil || *got.DueDate != "2027-01-15" {
			t.Errorf("%s: due date = %v, want 2027-01-15", stage, got.DueDate)
		}
		if len(got.Labels) != 1 || got.Labels[0].ID != f.LabelID {
			t.Errorf("%s: labels = %+v, want the board label", stage, got.Labels)
		}
	}
	check("create response", created)
	check("read back", env.getTask(roleViewer, created.ID))

	taskPath := fmt.Sprintf("/tasks/%d", created.ID)

	// Omitted assignee, due date and labels stay as they are.
	env.must(roleEditor, http.MethodPatch, taskPath, map[string]any{
		"name": "Write docs", "description": "<p>Draft</p>", "priority": "high",
	}, http.StatusNoContent, nil)
	kept := env.getTask(roleOwner, created.ID)
	if kept.Description != "<p>Draft</p>" || kept.Assignee == nil || kept.DueDate == nil || len(kept.Labels) != 1 {
		t.Errorf("partial update changed omitted fields: %+v", kept)
	}

	// Null and [] clear them.
	env.must(roleEditor, http.MethodPatch, taskPath, map[string]any{
		"name": "Docs v2", "description": "", "priority": "low",
		"assignee_id": nil, "due_date": nil, "label_ids": []int64{},
	}, http.StatusNoContent, nil)
	cleared := env.getTask(roleOwner, created.ID)
	if cleared.Name != "Docs v2" || cleared.Priority != "low" || cleared.Description != "" ||
		cleared.Assignee != nil || cleared.DueDate != nil || len(cleared.Labels) != 0 {
		t.Errorf("cleared task = %+v", cleared)
	}
	if cleared.StatusID != f.ExtraStatus {
		t.Errorf("an edit moved the task to status %d", cleared.StatusID)
	}

	var activity struct {
		Items []struct {
			Action string `json:"action"`
		} `json:"items"`
		Total int `json:"total"`
	}
	env.must(roleViewer, http.MethodGet, taskPath+"/activity", nil, http.StatusOK, &activity)
	var actions []string
	for _, item := range activity.Items {
		actions = append(actions, item.Action)
	}
	if want := []string{"updated", "updated", "created"}; !slices.Equal(actions, want) || activity.Total != 3 {
		t.Errorf("activity = %v (total %d), want %v", actions, activity.Total, want)
	}

	env.must(roleEditor, http.MethodDelete, taskPath, nil, http.StatusNoContent, nil)
	env.expectStatus(roleOwner, http.MethodGet, taskPath, nil, http.StatusNotFound)
	env.expectStatus(roleOwner, http.MethodPatch, taskPath, map[string]any{"name": "Again", "description": "", "priority": "low"}, http.StatusNotFound)
	env.expectStatus(roleOwner, http.MethodDelete, taskPath, nil, http.StatusNotFound)

	var list apiTaskList
	env.must(roleOwner, http.MethodGet, fmt.Sprintf("/boards/%d/tasks", f.BoardID), nil, http.StatusOK, &list)
	if slices.Contains(ids(list.Items), created.ID) || list.Total != 1 {
		t.Errorf("board tasks after delete = %v (total %d), want only the fixture task", ids(list.Items), list.Total)
	}
}

func TestTaskValidationThroughAPI(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()
	other := env.newFixture()

	valid := func(extra map[string]any) map[string]any {
		fields := map[string]any{"board_id": f.BoardID, "name": "Task"}
		for key, value := range extra {
			fields[key] = value
		}
		return fields
	}
	cases := []struct {
		name string
		body any
		want int
	}{
		{"blank name", valid(map[string]any{"name": "   "}), http.StatusBadRequest},
		{"name too long", valid(map[string]any{"name": strings.Repeat("x", 201)}), http.StatusBadRequest},
		{"unknown field", valid(map[string]any{"user_id": env.userIDs[roleOutsider]}), http.StatusBadRequest},
		{"unknown priority", valid(map[string]any{"priority": "urgent"}), http.StatusBadRequest},
		{"invalid due date", valid(map[string]any{"due_date": "2027-13-01"}), http.StatusBadRequest},
		{"status without board", map[string]any{"name": "Task", "status_id": f.InitialStatus}, http.StatusBadRequest},
		{"status of another board", valid(map[string]any{"status_id": other.InitialStatus}), http.StatusNotFound},
		{"label of another board", valid(map[string]any{"label_ids": []int64{other.LabelID}}), http.StatusBadRequest},
		{"assignee outside the board", valid(map[string]any{"assignee_id": env.userIDs[roleOutsider]}), http.StatusBadRequest},
		{"viewer as assignee", valid(map[string]any{"assignee_id": env.userIDs[roleViewer]}), http.StatusBadRequest},
		{"missing board", valid(map[string]any{"board_id": 1 << 40}), http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env.t = t
			env.expectStatus(roleOwner, http.MethodPost, "/tasks", tc.body, tc.want)
		})
	}
	env.t = t

	var list apiTaskList
	env.must(roleOwner, http.MethodGet, fmt.Sprintf("/boards/%d/tasks", f.BoardID), nil, http.StatusOK, &list)
	if list.Total != 1 {
		t.Errorf("rejected requests created tasks: board has %d", list.Total)
	}

	// Edits are validated the same way.
	taskPath := fmt.Sprintf("/tasks/%d", f.TaskID)
	env.expectStatus(roleOwner, http.MethodPatch, taskPath, map[string]any{"name": "", "description": "", "priority": "low"}, http.StatusBadRequest)
	env.expectStatus(roleOwner, http.MethodPatch, taskPath, map[string]any{"name": "Task", "description": "", "priority": "low", "label_ids": []int64{other.LabelID}}, http.StatusBadRequest)
	env.expectStatus(roleOwner, http.MethodPatch, taskPath, map[string]any{"name": "Task", "description": "", "priority": "low", "assignee_id": env.userIDs[roleOutsider]}, http.StatusBadRequest)
	if got := env.getTask(roleOwner, f.TaskID); got.Name != "Task" || got.Assignee != nil || len(got.Labels) != 0 {
		t.Errorf("rejected edits changed the task: %+v", got)
	}
}

func TestTaskPaginationThroughAPI(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()

	// New tasks go to the end of the initial column, so the board lists
	// them in creation order.
	want := []int64{f.TaskID}
	for i := range 6 {
		want = append(want, env.createTask(roleEditor, map[string]any{"board_id": f.BoardID, "name": fmt.Sprintf("Task %d", i)}).ID)
	}

	var walked []int64
	for offset := 0; offset < len(want); offset += 3 {
		var page apiTaskList
		env.must(roleViewer, http.MethodGet, fmt.Sprintf("/boards/%d/tasks?limit=3&offset=%d", f.BoardID, offset), nil, http.StatusOK, &page)
		if page.Total != len(want) || page.Limit != 3 || page.Offset != offset {
			t.Errorf("page at %d: total %d, limit %d, offset %d", offset, page.Total, page.Limit, page.Offset)
		}
		if wantLen := min(3, len(want)-offset); len(page.Items) != wantLen {
			t.Errorf("page at %d has %d tasks, want %d", offset, len(page.Items), wantLen)
		}
		walked = append(walked, ids(page.Items)...)
	}
	if !slices.Equal(walked, want) {
		t.Errorf("pages = %v, want every task once in board order %v", walked, want)
	}

	var past apiTaskList
	status, data := env.do(roleViewer, http.MethodGet, fmt.Sprintf("/boards/%d/tasks?offset=%d", f.BoardID, len(want)), nil)
	if status != http.StatusOK || !strings.Contains(string(data), `"items":[]`) {
		t.Errorf("page past the end: status %d, body %s, want an empty items array", status, data)
	}
	env.must(roleViewer, http.MethodGet, fmt.Sprintf("/boards/%d/tasks", f.BoardID), nil, http.StatusOK, &past)
	if past.Limit != 20 || past.Offset != 0 || len(past.Items) != len(want) {
		t.Errorf("default page: limit %d, offset %d, %d tasks", past.Limit, past.Offset, len(past.Items))
	}

	// GET /tasks lists the newest first.
	var newest []int64
	for offset := 0; offset < len(want); offset += 4 {
		var page apiTaskList
		env.must(roleEditor, http.MethodGet, fmt.Sprintf("/tasks?limit=4&offset=%d", offset), nil, http.StatusOK, &page)
		newest = append(newest, ids(page.Items)...)
	}
	reversed := slices.Clone(want)
	slices.Reverse(reversed)
	if !slices.Equal(newest, reversed) {
		t.Errorf("GET /tasks pages = %v, want newest first %v", newest, reversed)
	}

	for _, query := range []string{
		"limit=0", "limit=101", "limit=-1", "limit=abc", "limit=", "limit=1&limit=2",
		"offset=-1", "offset=1.5", "limit=%2B3",
	} {
		for _, base := range []string{"/tasks", fmt.Sprintf("/boards/%d/tasks", f.BoardID)} {
			env.expectStatus(roleOwner, http.MethodGet, base+"?"+query, nil, http.StatusBadRequest)
		}
	}
	env.expectStatus(roleOwner, http.MethodGet, "/tasks?limit=100", nil, http.StatusOK)
}

func TestTaskListsAreScopedThroughAPI(t *testing.T) {
	env := newAuthzEnv(t)
	shared := env.newFixture()

	// A board of the owner's that the editor and the viewer are not on.
	var private struct{ ID int64 }
	env.must(roleOwner, http.MethodPost, "/boards", map[string]any{"name": "Private"}, http.StatusCreated, &private)
	hidden := env.createTask(roleOwner, map[string]any{"board_id": private.ID, "name": "Hidden"})
	// A board of the outsider's.
	var foreign struct{ ID int64 }
	env.must(roleOutsider, http.MethodPost, "/boards", map[string]any{"name": "Foreign"}, http.StatusCreated, &foreign)
	foreignTask := env.createTask(roleOutsider, map[string]any{"board_id": foreign.ID, "name": "Foreign"})

	list := func(role, path string) []int64 {
		t.Helper()
		var page apiTaskList
		env.must(role, http.MethodGet, path, nil, http.StatusOK, &page)
		if page.Total != len(page.Items) {
			t.Errorf("%s as %s: total %d for %d tasks", path, role, page.Total, len(page.Items))
		}
		return ids(page.Items)
	}
	sameSet := func(got, want []int64) bool {
		got, want = slices.Clone(got), slices.Clone(want)
		slices.Sort(got)
		slices.Sort(want)
		return slices.Equal(got, want)
	}

	cases := []struct {
		role, path string
		want       []int64
	}{
		{roleOwner, "/tasks?limit=100", []int64{shared.TaskID, hidden.ID}},
		{roleEditor, "/tasks?limit=100", []int64{shared.TaskID}},
		{roleViewer, "/tasks?limit=100", []int64{shared.TaskID}},
		{roleOutsider, "/tasks?limit=100", []int64{foreignTask.ID}},
		{roleAdmin, "/tasks?limit=100", []int64{shared.TaskID, hidden.ID, foreignTask.ID}},
		{roleOwner, fmt.Sprintf("/boards/%d/tasks", private.ID), []int64{hidden.ID}},
		{roleOwner, fmt.Sprintf("/boards/%d/tasks", shared.BoardID), []int64{shared.TaskID}},
		{roleAdmin, fmt.Sprintf("/boards/%d/tasks", foreign.ID), []int64{foreignTask.ID}},
	}
	for _, tc := range cases {
		if got := list(tc.role, tc.path); !sameSet(got, tc.want) {
			t.Errorf("%s as %s = %v, want %v", tc.path, tc.role, got, tc.want)
		}
	}
	env.expectStatus(roleEditor, http.MethodGet, fmt.Sprintf("/boards/%d/tasks", private.ID), nil, http.StatusNotFound)
}

func TestWorkflowOperationsThroughAPI(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()
	base := fmt.Sprintf("/boards/%d/statuses", f.BoardID)

	var review apiStatus
	env.must(roleOwner, http.MethodPost, base, map[string]any{"name": "Review", "color": "#16A34A"}, http.StatusCreated, &review)
	statuses := env.listStatuses(f.BoardID)
	if last := statuses[len(statuses)-1]; last.ID != review.ID || review.Color != "#16a34a" || review.IsInitial {
		t.Errorf("new status = %+v, last in list = %+v; want it last, with a lowercase color", review, last)
	}

	env.expectStatus(roleOwner, http.MethodPost, base, map[string]any{"name": "Review", "color": "#16a34a"}, http.StatusConflict)
	env.expectStatus(roleOwner, http.MethodPost, base, map[string]any{"name": "Bad color", "color": "green"}, http.StatusBadRequest)
	env.expectStatus(roleOwner, http.MethodPost, base, map[string]any{"name": " ", "color": "#16a34a"}, http.StatusBadRequest)

	var renamed apiStatus
	env.must(roleOwner, http.MethodPatch, fmt.Sprintf("%s/%d", base, review.ID), map[string]any{"name": "QA", "color": "#0ea5e9"}, http.StatusOK, &renamed)
	if renamed.Name != "QA" || renamed.Color != "#0ea5e9" {
		t.Errorf("renamed status = %+v", renamed)
	}

	// Making QA initial demotes the old initial status, and new tasks
	// without a status go there.
	env.must(roleOwner, http.MethodPatch, fmt.Sprintf("%s/%d", base, review.ID), map[string]any{"is_initial": true}, http.StatusOK, nil)
	initials := 0
	for _, status := range env.listStatuses(f.BoardID) {
		if status.IsInitial {
			initials++
			if status.ID != review.ID {
				t.Errorf("status %d is still initial", status.ID)
			}
		}
	}
	if initials != 1 {
		t.Errorf("board has %d initial statuses, want 1", initials)
	}
	if got := env.createTask(roleEditor, map[string]any{"board_id": f.BoardID, "name": "In QA"}); got.StatusID != review.ID {
		t.Errorf("new task status = %d, want the new initial status %d", got.StatusID, review.ID)
	}
	env.expectStatus(roleOwner, http.MethodPatch, fmt.Sprintf("%s/%d", base, review.ID), map[string]any{"is_initial": false}, http.StatusConflict)

	// Reordering takes the complete list of the board's statuses.
	order := make([]int64, 0)
	for _, status := range env.listStatuses(f.BoardID) {
		order = append(order, status.ID)
	}
	slices.Reverse(order)
	var reordered struct {
		Items []apiStatus `json:"items"`
	}
	env.must(roleOwner, http.MethodPut, base+"/order", map[string]any{"status_ids": order}, http.StatusOK, &reordered)
	for i, status := range reordered.Items {
		if status.ID != order[i] {
			t.Fatalf("reordered statuses = %+v, want order %v", reordered.Items, order)
		}
	}
	env.expectStatus(roleOwner, http.MethodPut, base+"/order", map[string]any{"status_ids": order[1:]}, http.StatusConflict)
	env.expectStatus(roleOwner, http.MethodPut, base+"/order", map[string]any{"status_ids": append(slices.Clone(order[1:]), order[1])}, http.StatusConflict)

	// Deleting a status with tasks needs a target for them.
	moved := env.createTask(roleEditor, map[string]any{"board_id": f.BoardID, "status_id": f.ExtraStatus, "name": "Moves"})
	extraPath := fmt.Sprintf("%s/%d", base, f.ExtraStatus)
	env.expectStatus(roleOwner, http.MethodDelete, extraPath, nil, http.StatusConflict)
	env.expectStatus(roleOwner, http.MethodDelete, fmt.Sprintf("%s?target_status_id=%d", extraPath, f.ExtraStatus), nil, http.StatusConflict)
	env.expectStatus(roleOwner, http.MethodDelete, extraPath+"?target_status_id=abc", nil, http.StatusBadRequest)
	env.must(roleOwner, http.MethodDelete, fmt.Sprintf("%s?target_status_id=%d", extraPath, f.OtherStatus), nil, http.StatusNoContent, nil)
	if got := env.getTask(roleOwner, moved.ID); got.StatusID != f.OtherStatus {
		t.Errorf("task of the deleted status is in %d, want %d", got.StatusID, f.OtherStatus)
	}
	for _, status := range env.listStatuses(f.BoardID) {
		if status.ID == f.ExtraStatus {
			t.Errorf("deleted status is still listed")
		}
	}

	// Done is final until another status takes the flag; the final status
	// can neither be unset nor deleted.
	finalStatuses := func() []int64 {
		t.Helper()
		var ids []int64
		for _, status := range env.listStatuses(f.BoardID) {
			if status.IsFinal {
				ids = append(ids, status.ID)
			}
		}
		return ids
	}
	if review.IsFinal || len(finalStatuses()) != 1 {
		t.Errorf("final statuses = %v, new status final = %v; want one template final status", finalStatuses(), review.IsFinal)
	}
	otherPath := fmt.Sprintf("%s/%d", base, f.OtherStatus)
	var final apiStatus
	env.must(roleOwner, http.MethodPatch, otherPath, map[string]any{"is_final": true}, http.StatusOK, &final)
	if got := finalStatuses(); !final.IsFinal || len(got) != 1 || got[0] != f.OtherStatus {
		t.Errorf("final statuses = %v, want only %d", got, f.OtherStatus)
	}
	env.expectStatus(roleOwner, http.MethodPatch, otherPath, map[string]any{"is_final": false}, http.StatusConflict)
	env.expectStatus(roleEditor, http.MethodPatch, fmt.Sprintf("%s/%d", base, review.ID), map[string]any{"is_final": true}, http.StatusForbidden)
	env.expectStatus(roleOwner, http.MethodDelete, fmt.Sprintf("%s?target_status_id=%d", otherPath, review.ID), nil, http.StatusConflict)

	// The initial status cannot be deleted, even with a target.
	env.expectStatus(roleOwner, http.MethodDelete, fmt.Sprintf("%s/%d?target_status_id=%d", base, review.ID, f.OtherStatus), nil, http.StatusConflict)
	env.expectStatus(roleOwner, http.MethodDelete, fmt.Sprintf("%s/%d", base, 1<<40), nil, http.StatusNotFound)
}

func TestTaskArchiveThroughAPI(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()
	boardTasks := fmt.Sprintf("/boards/%d/tasks", f.BoardID)
	archivePath := fmt.Sprintf("/boards/%d/archived-tasks", f.BoardID)

	type archivedTask struct {
		apiTask
		ArchivedAt *string `json:"archived_at"`
		ArchivedBy *struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Email string `json:"email"`
		} `json:"archived_by"`
	}
	type archiveList struct {
		Items  []archivedTask `json:"items"`
		Total  int            `json:"total"`
		Limit  int            `json:"limit"`
		Offset int            `json:"offset"`
	}

	second := env.createTask(roleEditor, map[string]any{"board_id": f.BoardID, "name": "Weekly report"}).ID
	third := env.createTask(roleEditor, map[string]any{"board_id": f.BoardID, "name": "Third"}).ID

	var archived archivedTask
	env.must(roleEditor, http.MethodPost, fmt.Sprintf("/tasks/%d/archive", second), nil, http.StatusOK, &archived)
	if archived.ID != second || archived.ArchivedAt == nil || archived.ArchivedBy == nil ||
		archived.ArchivedBy.ID != env.userIDs[roleEditor] || archived.ArchivedBy.Email != env.emails[roleEditor] {
		t.Fatalf("archive response = %+v", archived)
	}

	// The board, the dashboard and the counts leave it out.
	var page apiTaskList
	env.must(roleViewer, http.MethodGet, boardTasks, nil, http.StatusOK, &page)
	if got := ids(page.Items); !slices.Equal(got, []int64{f.TaskID, third}) || page.Total != 2 {
		t.Errorf("board tasks = %v (total %d), want [%d %d]", got, page.Total, f.TaskID, third)
	}
	env.must(roleEditor, http.MethodGet, "/tasks?limit=100", nil, http.StatusOK, &page)
	if slices.Contains(ids(page.Items), second) {
		t.Errorf("GET /tasks lists the archived task: %v", ids(page.Items))
	}
	for _, status := range env.listStatuses(f.BoardID) {
		if status.ID == f.InitialStatus && status.TaskCount != 2 {
			t.Errorf("initial status task_count = %d, want 2", status.TaskCount)
		}
	}
	var boards struct {
		Items []struct {
			ID        int64 `json:"id"`
			TaskCount int   `json:"task_count"`
		} `json:"items"`
	}
	env.must(roleOwner, http.MethodGet, "/boards", nil, http.StatusOK, &boards)
	for _, item := range boards.Items {
		if item.ID == f.BoardID && item.TaskCount != 2 {
			t.Errorf("board task_count = %d, want 2", item.TaskCount)
		}
	}

	// The archive lists it, newest first, with the fixture's archived task.
	var list archiveList
	env.must(roleViewer, http.MethodGet, archivePath, nil, http.StatusOK, &list)
	if list.Total != 2 || list.Limit != 20 || list.Offset != 0 || len(list.Items) != 2 ||
		list.Items[0].ID != second || list.Items[1].ID != f.ArchivedTaskID {
		t.Errorf("archive list = %+v", list)
	}
	env.must(roleViewer, http.MethodGet, archivePath+"?q=%20WEEKLY%20&limit=1", nil, http.StatusOK, &list)
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != second {
		t.Errorf("search = %+v, want the weekly report", list)
	}
	env.must(roleViewer, http.MethodGet, archivePath+"?q=%25", nil, http.StatusOK, &list)
	if list.Total != 0 {
		t.Errorf("search for %% = %+v, want nothing", list)
	}
	env.must(roleViewer, http.MethodGet, archivePath+"?limit=1&offset=1", nil, http.StatusOK, &list)
	if list.Total != 2 || len(list.Items) != 1 || list.Items[0].ID != f.ArchivedTaskID {
		t.Errorf("second page = %+v", list)
	}
	for _, query := range []string{"limit=0", "limit=101", "offset=-1", "q=" + strings.Repeat("x", 201), "q=a&q=b", "q=%00"} {
		env.expectStatus(roleViewer, http.MethodGet, archivePath+"?"+query, nil, http.StatusBadRequest)
	}

	// The archived task keeps its history and comments readable.
	var activity struct {
		Items []struct {
			Action string `json:"action"`
		} `json:"items"`
	}
	env.must(roleViewer, http.MethodGet, fmt.Sprintf("/tasks/%d/activity", second), nil, http.StatusOK, &activity)
	if len(activity.Items) == 0 || activity.Items[0].Action != "archived" {
		t.Errorf("activity = %+v, want the archive first", activity.Items)
	}
	env.expectStatus(roleViewer, http.MethodGet, fmt.Sprintf("/tasks/%d/comments", second), nil, http.StatusOK)

	// Restoring puts it at the end of its column.
	var restored archivedTask
	env.must(roleOwner, http.MethodPost, fmt.Sprintf("/tasks/%d/restore", second), nil, http.StatusOK, &restored)
	if restored.ArchivedAt != nil || restored.ArchivedBy != nil || restored.StatusID != f.InitialStatus || restored.Position != 2 {
		t.Errorf("restore response = %+v", restored)
	}
	env.must(roleViewer, http.MethodGet, boardTasks, nil, http.StatusOK, &page)
	if got := ids(page.Items); !slices.Equal(got, []int64{f.TaskID, third, second}) {
		t.Errorf("board tasks after restore = %v", got)
	}
	env.must(roleViewer, http.MethodGet, archivePath, nil, http.StatusOK, &list)
	if list.Total != 1 || list.Items[0].ID != f.ArchivedTaskID {
		t.Errorf("archive after restore = %+v", list)
	}
	env.must(roleViewer, http.MethodGet, fmt.Sprintf("/tasks/%d/activity", second), nil, http.StatusOK, &activity)
	if len(activity.Items) == 0 || activity.Items[0].Action != "restored" {
		t.Errorf("activity = %+v, want the restore first", activity.Items)
	}

	// Unknown tasks and boards are not found.
	env.expectStatus(roleOwner, http.MethodPost, "/tasks/999999999/archive", nil, http.StatusNotFound)
	env.expectStatus(roleOwner, http.MethodGet, "/boards/999999999/archived-tasks", nil, http.StatusNotFound)
}

func TestTaskMoveAndOrderThroughAPI(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()
	boardTasks := fmt.Sprintf("/boards/%d/tasks", f.BoardID)

	first := f.TaskID
	second := env.createTask(roleEditor, map[string]any{"board_id": f.BoardID, "name": "Second"}).ID
	third := env.createTask(roleEditor, map[string]any{"board_id": f.BoardID, "name": "Third"}).ID

	column := func(statusID int64) []int64 {
		t.Helper()
		var page apiTaskList
		env.must(roleViewer, http.MethodGet, boardTasks+"?limit=100", nil, http.StatusOK, &page)
		var result []int64
		for _, item := range page.Items {
			if item.StatusID == statusID {
				result = append(result, item.ID)
			}
		}
		return result
	}

	env.must(roleEditor, http.MethodPatch, boardTasks+"/order", map[string]any{
		"status_id": f.InitialStatus, "task_ids": []int64{third, first, second},
	}, http.StatusOK, nil)
	if got := column(f.InitialStatus); !slices.Equal(got, []int64{third, first, second}) {
		t.Errorf("column after reorder = %v", got)
	}

	// A move names the complete destination column.
	env.must(roleEditor, http.MethodPatch, fmt.Sprintf("%s/%d/move", boardTasks, first), map[string]any{
		"status_id": f.OtherStatus, "task_ids": []int64{first},
	}, http.StatusOK, nil)
	env.must(roleEditor, http.MethodPatch, fmt.Sprintf("%s/%d/move", boardTasks, second), map[string]any{
		"status_id": f.OtherStatus, "task_ids": []int64{second, first},
	}, http.StatusOK, nil)
	if got := column(f.OtherStatus); !slices.Equal(got, []int64{second, first}) {
		t.Errorf("destination column = %v, want [%d %d]", got, second, first)
	}
	if got := column(f.InitialStatus); !slices.Equal(got, []int64{third}) {
		t.Errorf("source column = %v, want [%d]", got, third)
	}

	// A destination order built from a stale board is refused and changes
	// nothing.
	env.expectStatus(roleEditor, http.MethodPatch, fmt.Sprintf("%s/%d/move", boardTasks, third), map[string]any{
		"status_id": f.OtherStatus, "task_ids": []int64{third, first},
	}, http.StatusConflict)
	if got := column(f.InitialStatus); !slices.Equal(got, []int64{third}) {
		t.Errorf("refused move changed the source column: %v", got)
	}

	// After a teammate reorders the destination column, a move built from
	// the old order is refused as well and changes nothing.
	env.must(roleEditor, http.MethodPatch, fmt.Sprintf("%s/%d/move", boardTasks, second), map[string]any{
		"status_id": f.OtherStatus, "task_ids": []int64{first, second},
	}, http.StatusOK, nil)
	env.expectStatus(roleEditor, http.MethodPatch, fmt.Sprintf("%s/%d/move", boardTasks, third), map[string]any{
		"status_id": f.OtherStatus, "task_ids": []int64{second, third, first},
	}, http.StatusConflict)
	if got := column(f.OtherStatus); !slices.Equal(got, []int64{first, second}) {
		t.Errorf("stale-order move changed the destination column: %v", got)
	}
	if got := column(f.InitialStatus); !slices.Equal(got, []int64{third}) {
		t.Errorf("stale-order move changed the source column: %v", got)
	}

	// A reorder names the complete column too.
	env.expectStatus(roleEditor, http.MethodPatch, boardTasks+"/order", map[string]any{
		"status_id": f.OtherStatus, "task_ids": []int64{first},
	}, http.StatusBadRequest)
	env.expectStatus(roleEditor, http.MethodPatch, fmt.Sprintf("%s/%d/move", boardTasks, third), map[string]any{
		"status_id": f.OtherStatus, "task_ids": []int64{second, first},
	}, http.StatusBadRequest)

	other := env.newFixture()
	env.expectStatus(roleEditor, http.MethodPatch, fmt.Sprintf("%s/%d/move", boardTasks, third), map[string]any{
		"status_id": other.InitialStatus, "task_ids": []int64{third},
	}, http.StatusNotFound)
	env.expectStatus(roleOwner, http.MethodPatch, fmt.Sprintf("%s/%d/move", boardTasks, other.TaskID), map[string]any{
		"status_id": f.OtherStatus, "task_ids": []int64{second, first, other.TaskID},
	}, http.StatusNotFound)
}
