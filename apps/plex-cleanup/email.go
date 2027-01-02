package main

import (
	"fmt"
	"html"
	"strings"
)

// Limit the template to generic copy, a deadline and an opaque link.
func (m *resendMailer) renderEmail(n notice) (subject, plain, markup string) {
	link := m.origin + "/#review=" + n.Token
	deadline := n.Created.Add(reviewHold).UTC().Format("Mon, Jan 2, 2006 at 3:04 PM MST")
	subject = "Want to keep something you requested?"
	label := "REMOVAL REQUEST"
	title := "Want to keep it?"
	intro := "Someone asked to remove an item you requested. Sign in to Plex Purge and choose <strong>Mark to keep</strong> to stop the removal."
	if len(n.Items) > 1 {
		intro = "Someone asked to remove several items you requested. Sign in to Plex Purge and choose <strong>Mark to keep</strong> on any of them to stop the entire request."
	}
	detail := "Review by"
	action := "Review request"
	note := "If you’re happy to let it go, no action is needed. An admin still needs to approve removal after the review period."
	if n.Owner {
		subject = "A member stopped a removal"
		label = "REMOVAL BLOCKED"
		title = "Marked to keep"
		intro = "A member saved an item in a pending removal request. The entire request is now blocked."
		detail = "Saved on"
		deadline = n.Created.UTC().Format("Mon, Jan 2, 2006 at 3:04 PM MST")
		action = "View saved item"
		note = "No action is needed. Removing the keep mark won’t restart this request."
	}
	footer := "Manage email alerts in Plex Purge under Notifications."
	plain = title + "\n\n" + strings.NewReplacer("<strong>", "", "</strong>", "").Replace(intro) + "\n\n" + detail + " " + deadline + "\n\n" + action + ": " + link + "\n\n" + note + "\n\n" + footer
	markup = fmt.Sprintf(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="dark"><title>%s</title></head>
<body style="margin:0;background:#101114;color:#f5f5f6;font-family:Arial,Helvetica,sans-serif">
<table role="presentation" width="100%%" cellspacing="0" cellpadding="0" bgcolor="#101114"><tr><td align="center" style="padding:32px 14px">
<table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="max-width:520px;text-align:left;color:#f5f5f6;font-family:Arial,Helvetica,sans-serif">
<tr><td style="padding:0 4px 20px;font-size:21px;letter-spacing:-.7px;font-weight:bold">Plex <span style="color:#f2ad22">Purge</span></td></tr>
<tr><td bgcolor="#1b1d23" style="border:1px solid #30333a;border-radius:18px;padding:30px 26px">
<div style="font-size:11px;font-weight:bold;letter-spacing:1.8px;color:#f2ad22">%s</div>
<h1 style="font-size:30px;line-height:36px;letter-spacing:-1px;margin:10px 0 14px">%s</h1>
<p style="font-size:16px;line-height:25px;color:#d4d6dc;margin:0 0 22px">%s</p>
<table role="presentation" width="100%%" cellspacing="0" cellpadding="0"><tr><td style="padding:2px 0 2px 14px;border-left:3px solid #f2ad22;font-size:15px;line-height:23px"><span style="font-size:13px;color:#b3b7c1">%s</span><br><strong>%s</strong></td></tr></table>
<table role="presentation" width="100%%" cellspacing="0" cellpadding="0"><tr><td style="padding:25px 0 19px"><table role="presentation" width="100%%" cellspacing="0" cellpadding="0"><tr><td align="center" bgcolor="#f2ad22" style="border-radius:9px;mso-padding-alt:15px 20px"><a href="%s" style="display:block;padding:15px 20px;text-decoration:none;color:#181409;font-size:16px;font-weight:bold">%s</a></td></tr></table></td></tr></table>
<p style="font-size:14px;line-height:22px;color:#b3b7c1;margin:0">%s</p></td></tr>
<tr><td align="center" style="padding:20px 8px 0;color:#a1a5b0;font-size:13px;line-height:20px">%s</td></tr>
</table></td></tr></table></body></html>`, subject, label, title, intro, detail, deadline, html.EscapeString(link), action, note, footer)
	return
}
