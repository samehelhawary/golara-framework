package mail

import "testing"

// MailMailableAssertionsTest.
func TestAssertions(t *testing.T) {
	m := New().From("from@example.com").To("to@example.com").Cc("cc@example.com").Bcc("bcc@example.com").ReplyTo("r@example.com").
		Subject("Hi").Tag("t").Metadata("k", "v").AttachData([]byte("d"), "d.txt").
		Markdown(View("mail.basic", map[string]any{"name": "<Taylor>"}))
	a := Assert(t, m, testMarkdown())
	a.SeeInHTML("<Taylor>").DontSeeInHTML("<Taylor>", false).SeeInHTML("&lt;Taylor&gt;", false).
		SeeInOrderInHTML([]string{"Hello", "View Order", "Panel content"}).
		SeeInText("# Hello <Taylor>").DontSeeInText("<p>").SeeInOrderInText([]string{"Hello", "Thanks"}).
		HasFrom("from@example.com").HasTo("to@example.com").HasCc("cc@example.com").HasBcc("bcc@example.com").
		HasReplyTo("r@example.com").HasSubject("Hi").HasTag("t").HasMetadata("k", "v").
		HasAttachedData([]byte("d"), "d.txt").HasAttachment(AttachmentFromBytes([]byte("d"), "d.txt"))
	if a.HTML() == "" || a.Text() == "" || a.Mail() == nil {
		t.Error("getters")
	}

	r := &recorder{}
	b := Assert(r, m, testMarkdown())
	b.SeeInHTML("nope").DontSeeInHTML("Panel content").SeeInOrderInHTML([]string{"Panel content", "Hello"}).
		SeeInText("nope").DontSeeInText("Hello").SeeInOrderInText([]string{"Thanks", "Hello"}).
		HasFrom("x@example.com").HasTo("x@example.com").HasCc("x@example.com").HasBcc("x@example.com").
		HasReplyTo("x@example.com").HasSubject("x").HasTag("x").HasMetadata("k", "x").
		HasAttachedData([]byte("x"), "x").HasAttachment(AttachmentFromPath("x"))
	if len(r.failures) != 16 {
		t.Errorf("failures = %d: %q", len(r.failures), r.failures)
	}
	r = &recorder{}
	Assert(r, New())
	if len(r.failures) != 1 {
		t.Error("render error")
	}
	m2, _, _ := queueSetup(t)
	_ = m2
	Assert(t, New().HTML("<b>x</b>")).SeeInHTML("<b>x</b>", false)
}
