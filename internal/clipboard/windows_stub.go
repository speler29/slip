//go:build !windows

package clipboard

type windowsBackend struct{}

func (b *windowsBackend) Name() string { return "windows" }

func (b *windowsBackend) Copy(string) error {
	return fmtUnavailable()
}

func fmtUnavailable() error {
	return errWindowsOnly
}

var errWindowsOnly = errStr("windows clipboard only available on Windows")

type errStr string

func (e errStr) Error() string { return string(e) }
