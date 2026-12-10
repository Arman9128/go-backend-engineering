package task

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/microcosm-cc/bluemonday"
)

// MaxDescriptionLength bounds a sanitized description, in bytes of HTML.
const MaxDescriptionLength = 20000

const maxTaskNameLength = 200

// descriptionPolicy keeps the formatting the rich-text editor produces and
// drops everything else: scripts, styles, event handlers, images and
// links other than http, https and mailto.
var descriptionPolicy = func() *bluemonday.Policy {
	policy := bluemonday.NewPolicy()
	policy.AllowElements(
		"p", "br", "strong", "b", "em", "i", "u", "s",
		"h1", "h2", "h3", "blockquote", "pre", "code",
		"ul", "ol", "li", "hr",
	)
	policy.AllowAttrs("start").Matching(regexp.MustCompile(`^[0-9]{1,6}$`)).OnElements("ol")
	policy.AllowAttrs("class").Matching(regexp.MustCompile(`^language-[A-Za-z0-9_+-]{1,30}$`)).OnElements("code")
	policy.AllowAttrs("href").OnElements("a")
	policy.AllowURLSchemes("http", "https", "mailto")
	policy.RequireParseableURLs(true)
	policy.RequireNoFollowOnLinks(true)
	policy.RequireNoReferrerOnLinks(true)
	policy.AddTargetBlankToFullyQualifiedLinks(true)
	return policy
}()

var textOnlyPolicy = bluemonday.StrictPolicy()

// SanitizeDescription returns description as safe HTML. A description with
// no visible text, such as the editor's empty "<p></p>", becomes "".
func SanitizeDescription(description string) (string, error) {
	clean := strings.TrimSpace(descriptionPolicy.Sanitize(description))
	text := html.UnescapeString(textOnlyPolicy.Sanitize(clean))
	if strings.TrimSpace(strings.ReplaceAll(text, " ", " ")) == "" {
		return "", nil
	}
	if len(clean) > MaxDescriptionLength {
		return "", fmt.Errorf("description is longer than %d bytes: %w", MaxDescriptionLength, ErrInvalidTask)
	}
	return clean, nil
}

// normalizeTaskFields trims and validates a task's name, description and
// priority. An empty priority stays empty: callers decide its meaning.
func normalizeTaskFields(name, description, priority string) (string, string, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxTaskNameLength {
		return "", "", "", fmt.Errorf("name must contain 1 to %d characters: %w", maxTaskNameLength, ErrInvalidTask)
	}
	description, err := SanitizeDescription(description)
	if err != nil {
		return "", "", "", err
	}
	priority = strings.TrimSpace(priority)
	if priority != "" && !IsValidPriority(priority) {
		return "", "", "", fmt.Errorf("priority %q: %w", priority, ErrInvalidTask)
	}
	return name, description, priority, nil
}
