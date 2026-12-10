package task

import (
	"errors"
	"strings"
	"testing"
)

func TestSanitizeDescription(t *testing.T) {
	tests := []struct {
		name, input, want string
	}{
		{"empty editor", "<p></p>", ""},
		{"whitespace only", "<p>&nbsp; </p><p><br></p>", ""},
		{"formatting kept", "<p><strong>bold</strong> <em>it</em> <u>u</u> <s>s</s></p>",
			"<p><strong>bold</strong> <em>it</em> <u>u</u> <s>s</s></p>"},
		{"lists and headings kept", "<h2>Plan</h2><ul><li><p>one</p></li></ul><ol start=\"3\"><li>x</li></ol>",
			"<h2>Plan</h2><ul><li><p>one</p></li></ul><ol start=\"3\"><li>x</li></ol>"},
		{"code block language kept", `<pre><code class="language-go">x := 1</code></pre>`,
			`<pre><code class="language-go">x := 1</code></pre>`},
		{"script removed", `<p>hi</p><script>alert(1)</script>`, "<p>hi</p>"},
		{"event handler removed", `<p onclick="alert(1)">hi</p>`, "<p>hi</p>"},
		{"style and image removed", `<p style="color:red">hi<img src="x" onerror="alert(1)"></p>`, "<p>hi</p>"},
		{"javascript link removed", `<p><a href="javascript:alert(1)">x</a></p>`, "<p>x</p>"},
		{"plain text kept", "just text", "just text"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := SanitizeDescription(test.input)
			if err != nil {
				t.Fatalf("SanitizeDescription: %v", err)
			}
			if got != test.want {
				t.Errorf("SanitizeDescription(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

func TestSanitizeDescriptionLinks(t *testing.T) {
	got, err := SanitizeDescription(`<p><a href="https://example.com/a">site</a></p>`)
	if err != nil {
		t.Fatalf("SanitizeDescription: %v", err)
	}
	for _, want := range []string{`href="https://example.com/a"`, `nofollow`, `noreferrer`, `target="_blank"`} {
		if !strings.Contains(got, want) {
			t.Errorf("link %q lacks %s", got, want)
		}
	}
}

func TestSanitizeDescriptionTooLong(t *testing.T) {
	long := "<p>" + strings.Repeat("a", MaxDescriptionLength) + "</p>"
	if _, err := SanitizeDescription(long); !errors.Is(err, ErrInvalidTask) {
		t.Errorf("error = %v, want ErrInvalidTask", err)
	}
}

func TestNormalizeTaskFields(t *testing.T) {
	name, description, priority, err := normalizeTaskFields("  Fix login  ", "<p>x</p>", "high")
	if err != nil || name != "Fix login" || description != "<p>x</p>" || priority != PriorityHigh {
		t.Fatalf("normalizeTaskFields = %q, %q, %q, %v", name, description, priority, err)
	}

	if _, _, priority, err := normalizeTaskFields("ok", "", ""); err != nil || priority != "" {
		t.Errorf("empty priority = %q, %v, want it kept empty", priority, err)
	}
	for _, test := range []struct{ name, priority string }{
		{"  ", "low"},
		{strings.Repeat("x", maxTaskNameLength+1), "low"},
		{"ok", "urgent"},
	} {
		if _, _, _, err := normalizeTaskFields(test.name, "", test.priority); !errors.Is(err, ErrInvalidTask) {
			t.Errorf("normalizeTaskFields(%q, %q) error = %v, want ErrInvalidTask", test.name, test.priority, err)
		}
	}
}
