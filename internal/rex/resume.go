package rex

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// ResumeTokenEnv is the token a terminal hands a program for its reports of how to start it again, see
// ReportResume.
const ResumeTokenEnv = "OSC7577_TOKEN"

// ReportResume tells the terminal how to start this process again once the terminal restarts, argv, as
// the Program Resume Protocol (OSC 7577) says, when the terminal handed it a token. It takes the token
// out of this process's environment either way, so what it starts cannot report as it.
func ReportResume(w io.Writer, argv []string) error {
	token := os.Getenv(ResumeTokenEnv)
	os.Unsetenv(ResumeTokenEnv)
	if token == "" {
		return nil
	}
	_, err := io.WriteString(w, resumeReport(token, os.Getpid(), time.Now(), argv))
	return err
}

// resumeReport is the OSC 7577 report that the process pid, at now, resumes as argv, signed with token.
func resumeReport(token string, pid int, now time.Time, argv []string) string {
	words := make([]string, len(argv))
	for i, a := range argv {
		words[i] = base64.StdEncoding.EncodeToString([]byte(a))
	}
	body := fmt.Sprintf("pid=%d:time=%d:argv=%s", pid, now.Unix(), strings.Join(words, ","))
	mac := sha256.Sum256([]byte(body + ":" + token))
	return "\x1b]7577;" + body + ":mac=" + hex.EncodeToString(mac[:]) + "\x1b\\"
}
