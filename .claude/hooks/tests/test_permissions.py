import json
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


PROJECT_ROOT = Path(__file__).resolve().parents[3]
HOOK_SOURCE = PROJECT_ROOT / ".claude/hooks/enforce-agent-permissions.py"


class HookTestCase(unittest.TestCase):
    """Runs a copy of the hook in a scratch project with one active task."""

    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.root = Path(self.temp_dir.name)

        hook_dir = self.root / ".claude/hooks"
        hook_dir.mkdir(parents=True)
        self.hook = hook_dir / "enforce-agent-permissions.py"
        shutil.copy2(HOOK_SOURCE, self.hook)

        (self.root / ".claude/workflow").mkdir(parents=True)
        (self.root / "internal/tasks").mkdir(parents=True)
        (self.root / "docs").mkdir()

        self.active_task = {
            "task_id": "TEST-001",
            "level": "S",
            "status": "IMPLEMENTATION_APPROVED",
            "approved_by": "user",
            "allowed_paths": ["internal/tasks/service.go", "README.md"],
            "docs_paths": ["docs/guide.md"],
        }
        self.write_task(self.active_task)

    def tearDown(self):
        self.temp_dir.cleanup()

    def write_task(self, task):
        (self.root / ".claude/workflow/active-task.json").write_text(
            json.dumps(task), encoding="utf-8"
        )

    def path(self, relative):
        return str(self.root / relative)

    def run_hook(self, role, tool, tool_input):
        event = {"tool_name": tool, "tool_input": tool_input}
        if role is not None:
            event["agent_type"] = role
        result = subprocess.run(
            [sys.executable, str(self.hook)],
            input=json.dumps(event),
            text=True,
            capture_output=True,
            cwd=self.root,
            timeout=5,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        if not result.stdout.strip():
            return None
        return json.loads(result.stdout)["hookSpecificOutput"]["permissionDecision"]

    def assert_allowed(self, role, tool, tool_input):
        self.assertIsNone(self.run_hook(role, tool, tool_input))

    def assert_denied(self, role, tool, tool_input):
        self.assertEqual(self.run_hook(role, tool, tool_input), "deny")

    def assert_asked(self, role, tool, tool_input):
        self.assertEqual(self.run_hook(role, tool, tool_input), "ask")

    def bash(self, role, command):
        return self.run_hook(role, "Bash", {"command": command})

    def write(self, relative, content="x"):
        return {"file_path": self.path(relative), "content": content}


class DeveloperEditTests(HookTestCase):
    def test_can_edit_approved_file(self):
        self.assert_allowed("full-stack-developer", "Write", self.write("internal/tasks/service.go"))

    def test_can_edit_readme_listed_in_task(self):
        self.assert_allowed("full-stack-developer", "Edit", self.write("README.md"))

    def test_cannot_edit_file_outside_scope(self):
        self.assert_denied("full-stack-developer", "Write", self.write("internal/tasks/other.go"))

    def test_cannot_edit_after_task_is_completed(self):
        self.write_task({**self.active_task, "status": "COMPLETED"})
        self.assert_denied("full-stack-developer", "Write", self.write("internal/tasks/service.go"))

    def test_cannot_edit_workflow_files(self):
        self.assert_denied("full-stack-developer", "Write", self.write(".claude/workflow/active-task.json", "{}"))

    def test_cannot_edit_claude_md(self):
        self.assert_denied("full-stack-developer", "Write", self.write("CLAUDE.md"))

    def test_reviewer_cannot_edit_files(self):
        self.assert_denied("code-reviewer", "Edit", self.write("internal/tasks/service.go"))


class DocumentationTests(HookTestCase):
    def test_guardian_can_edit_docs_path(self):
        self.assert_allowed("documentation-guardian", "Write", self.write("docs/guide.md"))

    def test_guardian_cannot_edit_readme_not_in_docs_paths(self):
        self.assert_denied("documentation-guardian", "Write", self.write("README.md"))

    def test_guardian_cannot_edit_source(self):
        self.assert_denied("documentation-guardian", "Write", self.write("internal/tasks/service.go"))


class ActiveTaskTests(HookTestCase):
    def propose(self, task):
        return self.run_hook(
            "orchestrator",
            "Write",
            {"file_path": self.path(".claude/workflow/active-task.json"), "content": json.dumps(task)},
        )

    def test_activation_asks_the_user(self):
        self.assertEqual(self.propose({**self.active_task, "task_id": "TEST-002"}), "ask")

    def test_closing_a_task_needs_no_confirmation(self):
        self.assertIsNone(self.propose({**self.active_task, "status": "COMPLETED"}))

    def test_malformed_json_is_denied(self):
        decision = self.run_hook(
            "orchestrator",
            "Write",
            {"file_path": self.path(".claude/workflow/active-task.json"), "content": "{invalid"},
        )
        self.assertEqual(decision, "deny")

    def test_protected_allowed_path_is_denied(self):
        for path in (".claude/hooks/enforce-agent-permissions.py", "CLAUDE.md", ".env", "../outside.go"):
            with self.subTest(path=path):
                self.assertEqual(self.propose({**self.active_task, "allowed_paths": [path]}), "deny")

    def test_source_file_in_docs_paths_is_denied(self):
        self.assertEqual(self.propose({**self.active_task, "docs_paths": ["internal/x.go"]}), "deny")

    def test_unknown_level_is_denied(self):
        self.assertEqual(self.propose({**self.active_task, "level": "XL"}), "deny")

    def test_activation_through_edit_is_denied(self):
        self.assert_denied(
            "orchestrator",
            "Edit",
            {"file_path": self.path(".claude/workflow/active-task.json"), "old_string": "a", "new_string": "b"},
        )


class OrchestratorTests(HookTestCase):
    def test_cannot_edit_application_source(self):
        self.assert_denied("orchestrator", "Write", self.write("internal/tasks/service.go"))

    def test_can_write_workflow_records(self):
        self.assert_allowed("orchestrator", "Write", self.write(".claude/workflow/QUEUE.md"))

    def test_missing_role_is_the_orchestrator(self):
        self.assert_allowed(None, "Write", self.write(".claude/workflow/tasks/T-1.md"))

    def test_coordination_tools(self):
        for tool in ("ToolSearch", "SendMessage", "ListAgents", "AskUserQuestion"):
            with self.subTest(tool=tool):
                self.assert_allowed("orchestrator", tool, {})
                self.assert_denied("spec-planner", tool, {})

    def test_can_start_known_agents_only(self):
        self.assert_allowed("orchestrator", "Agent", {"subagent_type": "spec-planner"})
        self.assert_denied("orchestrator", "Agent", {"subagent_type": "conflict-resolver"})
        self.assert_denied("orchestrator", "Agent", {"subagent_type": "untrusted-agent"})
        self.assert_denied("orchestrator", "Agent", {})

    def test_subagents_cannot_start_agents(self):
        self.assert_denied("full-stack-developer", "Agent", {"subagent_type": "code-reviewer"})
        self.assert_denied("conflict-resolver", "Agent", {"subagent_type": "security-auditor"})

    def test_handback(self):
        self.assert_allowed("spec-planner", "SubagentHandback", {})
        self.assert_denied("orchestrator", "SubagentHandback", {})


class GitTests(HookTestCase):
    def test_read_commands_are_allowed(self):
        for command in ("git status --short", "git diff --stat", "git diff -- internal/x.go",
                        "git log --oneline -n 5", "git show --stat HEAD"):
            with self.subTest(command=command):
                self.assertIsNone(self.bash("orchestrator", command))
                self.assertIsNone(self.bash("code-reviewer", command))

    def test_dangerous_read_options_are_denied(self):
        for command in ("git diff --output=/tmp/x", "git diff --no-index /etc/passwd x",
                        "git -c core.pager=sh status", "git show HEAD:.env", "git diff --ext-diff"):
            with self.subTest(command=command):
                self.assertEqual(self.bash("orchestrator", command), "deny")

    def test_reviewer_cannot_commit(self):
        self.assertEqual(self.bash("code-reviewer", "git add internal/x.go"), "deny")

    def test_reviewer_cannot_run_frontend_tests(self):
        self.assertEqual(self.bash("code-reviewer", "npm --prefix web run test"), "deny")

    def test_add_asks_with_explicit_paths(self):
        self.assertEqual(self.bash("orchestrator", "git add internal/x.go README.md"), "ask")

    def test_add_everything_or_secrets_is_denied(self):
        for command in ("git add .", "git add -A", "git add .env", "git add"):
            with self.subTest(command=command):
                self.assertEqual(self.bash("orchestrator", command), "deny")

    def test_commit_asks_with_clean_message(self):
        (self.root / ".claude/workflow/commit-msg.txt").write_text("fix: something\n")
        self.assertEqual(self.bash("orchestrator", "git commit -F .claude/workflow/commit-msg.txt"), "ask")

    def test_commit_with_co_author_is_denied(self):
        (self.root / ".claude/workflow/commit-msg.txt").write_text(
            "fix: x\n\nCo-Authored-By: Claude <noreply@anthropic.com>\n"
        )
        self.assertEqual(self.bash("orchestrator", "git commit -F .claude/workflow/commit-msg.txt"), "deny")

    def test_commit_other_forms_are_denied(self):
        for command in ("git commit -m fix", "git commit --amend", "git commit -F /tmp/msg"):
            with self.subTest(command=command):
                self.assertEqual(self.bash("orchestrator", command), "deny")

    def test_push_main_asks_and_force_is_denied(self):
        self.assertEqual(self.bash("orchestrator", "git push origin main"), "ask")
        self.assertEqual(self.bash("orchestrator", "git push --force origin main"), "deny")

    def test_history_rewrites_are_denied(self):
        for command in ("git reset --hard HEAD~1", "git rebase main", "git checkout -- .", "git clean -fd"):
            with self.subTest(command=command):
                self.assertEqual(self.bash("orchestrator", command), "deny")

    def test_developer_cannot_use_git(self):
        self.assertEqual(self.bash("full-stack-developer", "git status"), "deny")


class OrchestratorShellTests(HookTestCase):
    def test_read_commands(self):
        for command in ("ls -la .claude", "cat README.md", "head -n 20 internal/x.go", "grep -n func internal/x.go"):
            with self.subTest(command=command):
                self.assertIsNone(self.bash("orchestrator", command))

    def test_secret_and_outside_reads_are_denied(self):
        for command in ("cat .env", "cat /etc/passwd", "cat ../other/file", "grep -r PASSWORD .",
                        "grep --recursive x .", "head .env.local"):
            with self.subTest(command=command):
                self.assertEqual(self.bash("orchestrator", command), "deny")

    def test_cannot_run_tests_or_other_commands(self):
        for command in ("go test ./...", "scripts/integration-test.sh ./...", "rm -rf internal", "python3 -c 1"):
            with self.subTest(command=command):
                self.assertEqual(self.bash("orchestrator", command), "deny")


class DeveloperShellTests(HookTestCase):
    def test_build_vet_and_unit_tests(self):
        for command in ("go build ./...", "go vet ./internal/tasks/", "go test ./internal/tasks/",
                        "go test -race -count=1 -run TestX ./internal/tasks/...", "gofmt -l internal/tasks/service.go",
                        "npx --prefix web tsc --noEmit -p web", "npm --prefix web run lint", "npm --prefix web run test"):
            with self.subTest(command=command):
                self.assertIsNone(self.bash("full-stack-developer", command))

    def test_gofmt_write_only_on_task_files(self):
        self.assertIsNone(self.bash("full-stack-developer", "gofmt -w internal/tasks/service.go"))
        self.assertEqual(self.bash("full-stack-developer", "gofmt -w internal/tasks/other.go"), "deny")
        self.assertEqual(self.bash("test-validator", "gofmt -w internal/tasks/service.go"), "deny")

    def test_other_commands_are_denied(self):
        for command in ("python3 -c 'print(1)'", "go run ./cmd/api", "go test -exec sh ./...",
                        "scripts/integration-test.sh ./...",
                        # Without -p web, tsc runs from the root and checks nothing.
                        "npx --prefix web tsc --noEmit",
                        # Only the plain test script: no watch mode, no other runners, no installs.
                        "npm --prefix web run test -- --watch", "npx --prefix web vitest run", "npm --prefix web install",
                        "npm --prefix web run test:watch", "npm --prefix web test"):
            with self.subTest(command=command):
                self.assertEqual(self.bash("full-stack-developer", command), "deny")


class ValidatorTests(HookTestCase):
    def test_allowed_commands(self):
        for command in ("go test -race -count=1 ./...", "go vet ./...", "go test -v ./internal/outbox/",
                        "POSTGRES_INTEGRATION=1 REDIS_INTEGRATION=1 go test -race -count=1 ./...",
                        "scripts/integration-test.sh ./cmd/... ./internal/...",
                        "./scripts/integration-test.sh -v -run TestListen ./internal/outbox/",
                        "gofmt -l cmd internal", "staticcheck ./...", "npm --prefix web run build", "npm --prefix web run test",
                        "python3 -m unittest discover -s .claude/hooks/tests"):
            with self.subTest(command=command):
                self.assertIsNone(self.bash("test-validator", command))

    def test_bypasses_are_denied(self):
        for command in ("go test -exec=sh ./...", "go test -exec sh ./...", "go test ./... && rm -rf /tmp/x",
                        "go test ../other/...", "go test -race", "go test ./... > out.txt",
                        "DB_PASSWORD=x scripts/integration-test.sh ./...",
                        "scripts/integration-test.sh ./... ; cat .env", "scripts/integration-test.sh",
                        "go test ./... &", "bash scripts/integration-test.sh ./..."):
            with self.subTest(command=command):
                self.assertEqual(self.bash("test-validator", command), "deny")

    def test_read_only_reviewers_cannot_run_commands(self):
        for role in ("spec-planner", "security-auditor", "architecture-reviewer", "documentation-guardian"):
            with self.subTest(role=role):
                self.assertEqual(self.bash(role, "go test ./..."), "deny")


class ReadTests(HookTestCase):
    def test_secret_files_are_denied(self):
        (self.root / ".env").write_text("SECRET=value\n")
        for role in ("code-reviewer", "full-stack-developer", "orchestrator"):
            with self.subTest(role=role):
                self.assert_denied(role, "Read", {"file_path": self.path(".env")})
                self.assert_denied(role, "Read", {"file_path": self.path(".env.local")})

    def test_outside_project_is_denied(self):
        self.assert_denied("code-reviewer", "Read", {"file_path": str(self.root.parent / "outside.txt")})

    def test_search_patterns_for_secrets_are_denied(self):
        self.assert_denied("code-reviewer", "Glob", {"pattern": ".env*"})
        self.assert_denied("code-reviewer", "Grep", {"pattern": "SECRET", "path": str(self.root), "glob": ".env*"})

    def test_github_workflows_are_readable(self):
        self.assert_allowed("code-reviewer", "Read", {"file_path": self.path(".github/workflows/ci.yml")})

    def test_unknown_role_is_denied(self):
        self.assert_denied("unknown-agent", "Read", {"file_path": self.path("internal/tasks/service.go")})

    def test_unknown_tool_is_denied(self):
        self.assert_denied("code-reviewer", "MCP__unknown__dangerous_write", {"path": "x"})


if __name__ == "__main__":
    unittest.main(verbosity=2)


class QuotedOperatorTests(HookTestCase):
    def test_alternation_inside_quotes_is_a_test_filter(self):
        for command in ("go test -run 'TestA|TestB' ./internal/tasks/",
                        'go test -run "TestA|TestB" ./internal/tasks/',
                        "scripts/integration-test.sh -v -run 'BoardActivity|ActivityBefore' ./internal/storage/ ./internal/httpapi/",
                        "go test -run='TestA|TestB' ./internal/tasks/"):
            with self.subTest(command=command):
                self.assertIsNone(self.bash("test-validator", command))

    def test_operators_outside_quotes_are_denied(self):
        for command in ("go test -run TestA|TestB ./internal/tasks/",
                        "go test ./... | cat", "go test ./...|cat", "go test ./... ; ls",
                        "go test ./... >out.txt", "go test ./... 2>&1", "go test ./... &",
                        "go test -run 'A' ./... || true", "( go test ./... )"):
            with self.subTest(command=command):
                self.assertEqual(self.bash("test-validator", command), "deny")

    def test_substitution_is_denied_even_in_quotes(self):
        for command in ('go test -run "$(id)" ./...', "go test -run '$(id)' ./...",
                        'go test -run "`id`" ./...', "go test -run 'A\nB' ./..."):
            with self.subTest(command=command):
                self.assertEqual(self.bash("test-validator", command), "deny")

    def test_unbalanced_quotes_are_denied(self):
        self.assertEqual(self.bash("test-validator", "go test -run 'A|B ./..."), "deny")


class EnvExampleTests(HookTestCase):
    def test_env_example_is_not_a_secret(self):
        (self.root / ".env.example").write_text("ACTIVITY_RETENTION_DAYS=0\n")
        self.assert_allowed("orchestrator", "Read", {"file_path": self.path(".env.example")})
        self.assertIsNone(self.bash("orchestrator", "cat .env.example"))
        self.assertEqual(self.bash("orchestrator", "git diff -- .env.example"), None)
        self.assertEqual(self.bash("orchestrator", "git add .env.example"), "ask")

    def test_developer_may_edit_env_example_when_listed(self):
        task = dict(self.active_task, allowed_paths=["internal/tasks/service.go", ".env.example"])
        self.write_task(task)
        self.assert_allowed("full-stack-developer", "Edit", {"file_path": self.path(".env.example")})

    def test_other_env_files_stay_secret(self):
        for name in (".env", ".env.local", ".env.production", ".env.example.local", ".env.examples"):
            with self.subTest(name=name):
                self.assert_denied("orchestrator", "Read", {"file_path": self.path(name)})
                self.assertEqual(self.bash("orchestrator", f"cat {name}"), "deny")
                self.assertEqual(self.bash("orchestrator", f"git add {name}"), "deny")
