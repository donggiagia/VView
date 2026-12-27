package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"vview/internal/files"
	"vview/internal/i18n"
	"vview/internal/session"
	"vview/internal/ui"
)

type saveInit struct {
	Lang string
	Req  ui.SaveRequest
}

// askSave has whoever sits here decide about a file. The question runs in its
// own process: Windows' file dialog loads other programs' extensions, which
// have no business where passwords are, and it is easy to take back.
//
// data is VView's own folder, which remembers where the last file was put.
func askSave(ctx context.Context, data, from string, it session.Item) session.Answer {
	last := filepath.Join(data, "save.dir")
	dir, _ := files.Folder()
	if b, err := os.ReadFile(last); err == nil {
		if st, err := os.Stat(string(b)); err == nil && st.IsDir() {
			dir = string(b)
		}
	}
	k, err := spawn("save", saveInit{Lang: i18n.Current(), Req: ui.SaveRequest{From: from, Name: it.Name, Size: size(it.Size),
		Dir: dir}})
	if err != nil {
		log.Printf("ask about a file: %v", err)
		return session.Answer{}
	}
	select {
	case line := <-k.lines: // "" if it ended without an answer
		var a session.Answer
		json.Unmarshal([]byte(line), &a)
		if a.Path != "" {
			os.WriteFile(last, []byte(filepath.Dir(a.Path)), 0o600)
		}
		return a
	case <-ctx.Done():
		k.tell("quit")
		return session.Answer{}
	}
}

// RunSave is the process that asks.
func RunSave() error {
	in := bufio.NewReader(os.Stdin)
	var i saveInit
	if err := readInit(in, &i); err != nil {
		return err
	}
	i18n.Set(i.Lang)
	go func() { // the offer was withdrawn, or VView is gone
		in.ReadString('\n')
		os.Exit(0)
	}()
	b, err := json.Marshal(session.Answer(ui.AskSave(i.Req)))
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(string(b))
}

func size(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	f, u := float64(n), 0
	for ; f >= 1000 && u < 4; u++ {
		f /= 1024
	}
	s := fmt.Sprintf("%.1f %cB", f, " KMGT"[u])
	switch i18n.Current() {
	case "vi", "ru", "fr", "de":
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// reveal shows a received file in Explorer.
func reveal(path string) error {
	if path == "" {
		return errors.New("Không mở được thư mục nhận file")
	}
	c := exec.Command("explorer.exe")
	// Explorer wants its quotes in a place Go would not put them. A path
	// cannot contain any.
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}
