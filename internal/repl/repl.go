package repl

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"gohana/internal/session"
)

// Run starts a stdin REPL. SQL statements are accumulated until a line ending
// with ';' is seen, then executed.
func Run(in io.Reader, out io.Writer, sess *session.Session) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 1<<20)

	fmt.Fprintln(out, "gohana — type SQL terminated by ';' (Ctrl-D to exit)")
	var buf strings.Builder
	prompt := func() {
		if buf.Len() == 0 {
			fmt.Fprint(out, "gohana> ")
		} else {
			fmt.Fprint(out, "     -> ")
		}
	}
	prompt()
	for scanner.Scan() {
		line := scanner.Text()
		buf.WriteString(line)
		buf.WriteByte('\n')
		if strings.Contains(line, ";") {
			sql := strings.TrimSpace(buf.String())
			sql = strings.TrimSuffix(sql, ";")
			buf.Reset()
			if sql == "" {
				prompt()
				continue
			}
			res, err := sess.Execute(sql)
			if err != nil {
				fmt.Fprintf(out, "ERROR: %v\n", err)
			} else {
				fmt.Fprint(out, res)
			}
		}
		prompt()
	}
	fmt.Fprintln(out)
	return scanner.Err()
}
