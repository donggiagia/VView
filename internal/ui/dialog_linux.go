package ui

import (
	"fmt"
	"html"
	"os"
	"time"

	"vview/internal/i18n"
)

const (
	kindInfo, kindQuestion = 0, 2
	answerYes, answerNo    = 1, 2
	settle                 = 600 * time.Millisecond // see AskSave on Windows: typing must not answer unread questions
)

// dialog shows a question and returns the button pressed. extra may add to it.
func dialog(kind int32, markup string, buttons []string, first int32, extra func(d uintptr)) int32 {
	d := gtk.messageDialogNew(0, 0, kind, 0, 0)
	gtk.messageDialogSetMarkup(d, markup)
	gtk.windowSetTitle(d, "VView")
	gtk.windowSetPosition(d, 1)
	gtk.windowSetKeepAbove(d, 1)
	gtk.windowSetSkipTaskbar(d, 0)
	for i, b := range buttons {
		gtk.dialogAddButton(d, b, int32(i+1))
	}
	gtk.dialogSetDefault(d, first)
	if extra != nil {
		extra(d)
	}
	gtk.widgetShowAll(d)
	since := time.Now()
	for {
		r := gtk.dialogRun(d)
		if extra != nil && r > 0 && time.Since(since) < settle {
			continue
		}
		if extra != nil {
			finish(r)
		}
		gtk.widgetDestroy(d)
		flush()
		return r
	}
}

// finish is what AskSave wants to know before its dialog is gone.
var finish func(answer int32)

// Ask puts a question, already translated, and reports whether the answer was
// yes. yesFirst has Enter mean yes.
func Ask(text string, yesFirst bool) bool {
	if err := openGTK(); err != nil {
		fmt.Fprintln(os.Stderr, text, err)
		return false
	}
	first := int32(answerNo)
	if yesFirst {
		first = answerYes
	}
	return dialog(kindQuestion, html.EscapeString(text), []string{i18n.T("Có"), i18n.T("Không")}, first, nil) == answerYes
}

// Alert shows a plain message box.
func Alert(text string) {
	text = i18n.T(text)
	if err := openGTK(); err != nil {
		fmt.Fprintln(os.Stderr, text)
		return
	}
	dialog(kindInfo, html.EscapeString(text), []string{"OK"}, 1, nil)
}

// AskSave asks whether to take a file and where to put it. It must be called
// on the main thread.
func AskSave(r SaveRequest) (a SaveAnswer) {
	if openGTK() != nil {
		return
	}
	markup := "<b>" + html.EscapeString(i18n.T("Nhận file từ máy {0}?", r.From)) + "</b>\n\n" +
		html.EscapeString(r.Name) + "\n" + html.EscapeString(r.Size)
	for {
		var rest uintptr
		finish = func(int32) { a.Rest = gtk.toggleGetActive(rest) != 0 }
		got := dialog(kindQuestion, markup, []string{i18n.T("Nhận và chọn chỗ lưu…"), i18n.T("Không nhận")}, answerNo, func(d uintptr) {
			rest = gtk.checkButtonNew(i18n.T("Không hỏi lại với các file gửi tiếp trong phiên này"))
			gtk.containerAdd(gtk.dialogGetContentArea(d), rest)
		})
		if got != answerYes {
			return
		}
		const save, accept = 1, -3
		c := gtk.chooserNativeNew(i18n.T("Lưu file vào đâu?"), 0, save, 0, 0)
		gtk.chooserSetOverwrite(c, 1)
		gtk.chooserSetFolder(c, r.Dir)
		gtk.chooserSetName(c, r.Name)
		ok := gtk.nativeDialogRun(c) == accept
		if ok {
			a.Path, a.Replace = gtk.chooserGetFilename(c), true
		}
		gtk.objectUnref(c)
		flush()
		if ok && a.Path != "" {
			return
		}
	}
}
