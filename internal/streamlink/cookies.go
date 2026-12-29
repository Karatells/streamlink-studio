package streamlink

import (
	"bufio"
	"os"
	"strings"
)

type cookie struct{ Domain, Name, Value string }

// parseNetscapeCookies parses a cookies.txt file and returns the cookies that
// apply to host.
func parseNetscapeCookies(path, host string) ([]cookie, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	host = strings.ToLower(host)
	var out []cookie
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		line = strings.TrimPrefix(line, "#HttpOnly_")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := strings.Split(line, "\t")
		if len(p) < 7 {
			continue
		}
		d := strings.ToLower(strings.TrimPrefix(p[0], "."))
		if host == d || strings.HasSuffix(host, "."+d) {
			out = append(out, cookie{d, p[5], p[6]})
		}
	}
	return out, sc.Err()
}

// ValidCookiesFile checks that the content looks like a Netscape cookies.txt.
func ValidCookiesFile(b []byte) bool {
	n := 0
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "#HttpOnly_"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(strings.Split(line, "\t")) >= 7 {
			n++
		}
	}
	return n > 0
}
