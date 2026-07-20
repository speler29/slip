package clipboard

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Backend describes a clipboard implementation.
type Backend interface {
	Name() string
	Copy(text string) error
}

// Detect picks the best available backend.
func Detect() Backend {
	if runtime.GOOS == "windows" {
		return &windowsBackend{}
	}
	if path, err := exec.LookPath("wl-copy"); err == nil && os.Getenv("WAYLAND_DISPLAY") != "" {
		return &cmdBackend{name: "wl-copy", path: path, args: nil}
	}
	if path, err := exec.LookPath("xclip"); err == nil {
		return &cmdBackend{name: "xclip", path: path, args: []string{"-selection", "clipboard"}}
	}
	if path, err := exec.LookPath("xsel"); err == nil {
		return &cmdBackend{name: "xsel", path: path, args: []string{"--clipboard", "--input"}}
	}
	if isSSH() {
		return &osc52Backend{}
	}
	return nil
}

func isSSH() bool {
	return os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != ""
}

type cmdBackend struct {
	name string
	path string
	args []string
}

func (b *cmdBackend) Name() string { return b.name }

func (b *cmdBackend) Copy(text string) error {
	cmd := exec.Command(b.path, b.args...)
	cmd.Stdin = strings.NewReader(text)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w (%s)", b.name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

type osc52Backend struct{}

func (b *osc52Backend) Name() string { return "osc52" }

func (b *osc52Backend) Copy(text string) error {
	enc := b64(text)
	seq := fmt.Sprintf("\033]52;c;%s\a", enc)
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("osc52: no controlling terminal available for safe clipboard write")
	}
	defer tty.Close()
	_, err = tty.WriteString(seq)
	return err
}

func b64(s string) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	data := []byte(s)
	var out strings.Builder
	for i := 0; i < len(data); i += 3 {
		var n uint32
		remain := len(data) - i
		switch {
		case remain >= 3:
			n = uint32(data[i])<<16 | uint32(data[i+1])<<8 | uint32(data[i+2])
			out.WriteByte(alphabet[(n>>18)&63])
			out.WriteByte(alphabet[(n>>12)&63])
			out.WriteByte(alphabet[(n>>6)&63])
			out.WriteByte(alphabet[n&63])
		case remain == 2:
			n = uint32(data[i])<<16 | uint32(data[i+1])<<8
			out.WriteByte(alphabet[(n>>18)&63])
			out.WriteByte(alphabet[(n>>12)&63])
			out.WriteByte(alphabet[(n>>6)&63])
			out.WriteByte('=')
		case remain == 1:
			n = uint32(data[i]) << 16
			out.WriteByte(alphabet[(n>>18)&63])
			out.WriteByte(alphabet[(n>>12)&63])
			out.WriteByte('=')
			out.WriteByte('=')
		}
	}
	return out.String()
}
