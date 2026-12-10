package mail

import (
	"bytes"
	"context"
	"fmt"
	htmltemplate "html/template"
	"strings"
	texttemplate "text/template"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

// InvitationSender writes board invitation emails; it implements
// task.InvitationSender.
type InvitationSender struct {
	sender interface {
		Send(ctx context.Context, message Message) error
	}
}

var _ task.InvitationSender = (*InvitationSender)(nil)

func NewInvitationSender(sender *SMTPSender) *InvitationSender {
	return &InvitationSender{sender: sender}
}

type invitationView struct {
	Inviter   string
	Board     string
	Role      string
	AcceptURL string
	Expires   string
}

var invitationText = texttemplate.Must(texttemplate.New("text").Parse(
	`{{.Inviter}} invited you to the board "{{.Board}}" on Task Platform as {{.Role}}.

Create your account and join the board:
{{.AcceptURL}}

You will choose your name and password on that page. The link works once and expires on {{.Expires}}.

If you did not expect this invitation, ignore this email.
`))

var invitationHTML = htmltemplate.Must(htmltemplate.New("html").Parse(`<!DOCTYPE html>
<html>
<body style="margin:0;padding:24px;background:#f6f8fc;font-family:Arial,Helvetica,sans-serif;color:#182230;">
  <table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:520px;margin:0 auto;background:#ffffff;border:1px solid #e9edf3;border-radius:12px;">
    <tr><td style="padding:28px;">
      <p style="margin:0 0 6px;font-size:12px;color:#8490a3;letter-spacing:1px;">TASK PLATFORM</p>
      <h1 style="margin:0 0 16px;font-size:20px;">You are invited to "{{.Board}}"</h1>
      <p style="margin:0 0 20px;font-size:14px;line-height:1.5;">{{.Inviter}} invited you to join the board as <strong>{{.Role}}</strong>. Create your account to start working on it.</p>
      <p style="margin:0 0 20px;"><a href="{{.AcceptURL}}" style="display:inline-block;padding:11px 18px;border-radius:8px;background:#5b67e8;color:#ffffff;font-size:14px;font-weight:bold;text-decoration:none;">Accept invitation</a></p>
      <p style="margin:0 0 8px;font-size:12px;color:#5a6578;line-height:1.5;">You will choose your name and password on that page. The link works once and expires on {{.Expires}}.</p>
      <p style="margin:0;font-size:12px;color:#8490a3;line-height:1.5;">If the button does not work, open this address:<br><a href="{{.AcceptURL}}" style="color:#5b67e8;word-break:break-all;">{{.AcceptURL}}</a></p>
    </td></tr>
  </table>
  <p style="max-width:520px;margin:12px auto 0;font-size:11px;color:#8490a3;">If you did not expect this invitation, ignore this email.</p>
</body>
</html>
`))

// SendBoardInvitation sends the invitation link to the invited email.
func (s *InvitationSender) SendBoardInvitation(ctx context.Context, email task.InvitationEmail) error {
	invitation := email.Invitation
	inviter := strings.TrimSpace(invitation.InvitedByName)
	if inviter == "" {
		inviter = "A board owner"
	}
	view := invitationView{
		Inviter:   inviter,
		Board:     invitation.BoardName,
		Role:      invitation.Role,
		AcceptURL: email.AcceptURL,
		Expires:   invitation.ExpiresAt.UTC().Format("2 January 2006, 15:04 UTC"),
	}

	var text, html bytes.Buffer
	if err := invitationText.Execute(&text, view); err != nil {
		return fmt.Errorf("render invitation text: %w", err)
	}
	if err := invitationHTML.Execute(&html, view); err != nil {
		return fmt.Errorf("render invitation HTML: %w", err)
	}

	// Names come from users: collapse whitespace so no line break reaches
	// the subject header.
	board := strings.Join(strings.Fields(invitation.BoardName), " ")
	inviter = strings.Join(strings.Fields(inviter), " ")
	return s.sender.Send(ctx, Message{
		To:      invitation.Email,
		Subject: fmt.Sprintf("%s invited you to %q on Task Platform", inviter, board),
		Text:    text.String(),
		HTML:    html.String(),
	})
}
