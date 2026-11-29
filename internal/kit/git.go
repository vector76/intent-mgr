package kit

import (
	"bytes"
	"math/rand/v2"
	"os/exec"
	"strings"
	"time"
)

// gitResult is one git run: its exit code and its output, decoded as the Python tools read
// it (text mode, so "\r\n" and a lone "\r" both read as "\n").
type gitResult struct {
	code           int
	stdout, stderr string
}

func (r gitResult) ok() bool { return r.code == 0 }

func universal(b []byte) string {
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// git runs git in dir with the kit's environment, as kitlib's _git does.
func (k *Kit) git(dir string, input *string, args ...string) gitResult {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = k.env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if input != nil {
		cmd.Stdin = strings.NewReader(*input)
	}
	err := cmd.Run()
	code := 0
	if err != nil {
		code = 1
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			errb.WriteString(err.Error())
		}
	}
	return gitResult{code, universal(out.Bytes()), universal(errb.Bytes())}
}

// g is git in this checkout (entry.py's g, without check).
func (k *Kit) g(args ...string) gitResult { return k.git(k.Repo, nil, args...) }

// gCheck is git in this checkout that fails the tool if git does (entry.py's g with check).
func (k *Kit) gCheck(args ...string) (gitResult, error) {
	r := k.g(args...)
	if !r.ok() {
		msg := strings.TrimSpace(r.stderr)
		if msg == "" {
			msg = strings.TrimSpace(r.stdout)
		}
		return r, failf("git %s:\n%s", strings.Join(args, " "), msg)
	}
	return r, nil
}

// gRetry is git in this checkout, retried while another session holds the index lock.
func (k *Kit) gRetry(input *string, args ...string) gitResult {
	var r gitResult
	for i := 0; i < 20; i++ {
		r = k.git(k.Repo, input, args...)
		if r.ok() || !strings.Contains(r.stderr+r.stdout, "index.lock") || i == 19 {
			return r
		}
		time.Sleep(time.Duration(200+rand.IntN(500)) * time.Millisecond)
	}
	return r
}
