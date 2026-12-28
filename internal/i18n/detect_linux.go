package i18n

import (
	"os"
	"strings"
)

// Detect guesses the user's language.
func Detect() string {
	var names []string
	for _, v := range []string{"LANGUAGE", "LC_ALL", "LC_MESSAGES", "LANG", "LC_TIME"} {
		for _, n := range strings.Split(os.Getenv(v), ":") {
			names = append(names, strings.ReplaceAll(n, "_", "-")) // vi_VN.UTF-8
		}
	}
	return Pick(names...)
}
