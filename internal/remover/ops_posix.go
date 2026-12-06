package remover

import (
	"io/fs"
	"os"
)

// PosixOps are the quarantine's changes on Linux: there is no registry,
// service manager or firewall to undo, only links.
type PosixOps struct{}

func (PosixOps) KeyExists(RegRef) bool             { return false }
func (PosixOps) ExportKey(RegRef, string) error    { return ErrUnsupported }
func (PosixOps) DeleteKey(RegRef) error            { return ErrUnsupported }
func (PosixOps) ImportReg(string, int) error       { return ErrUnsupported }
func (PosixOps) ReadValue(RegRef) (RegValue, bool) { return RegValue{}, false }
func (PosixOps) SetValue(RegRef, RegValue) error   { return ErrUnsupported }
func (PosixOps) DeleteValue(RegRef) error          { return ErrUnsupported }
func (PosixOps) DeleteService(string) error        { return ErrUnsupported }
func (PosixOps) ExportTask(string) (string, error) { return "", ErrUnsupported }
func (PosixOps) DeleteTask(string) error           { return ErrUnsupported }
func (PosixOps) CreateTask(string, string) error   { return ErrUnsupported }
func (PosixOps) RemoveFirewallRules([]string)      {}
func (PosixOps) EnvPath(string) (string, error)    { return "", ErrUnsupported }
func (PosixOps) SetEnvPath(string, string) error   { return ErrUnsupported }
func (PosixOps) MoveOnReboot(string, string) bool  { return false }
func (PosixOps) DeleteOnReboot(string) bool        { return false }

func (PosixOps) IsLink(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode()&fs.ModeSymlink != 0
}

func (PosixOps) ReadLink(p string) (LinkInfo, error) {
	t, err := os.Readlink(p)
	if err != nil {
		return LinkInfo{}, err
	}
	fi, _ := os.Stat(p)
	return LinkInfo{Path: p, Target: t, Dir: fi != nil && fi.IsDir()}, nil
}

func (PosixOps) MakeLink(p string, l LinkInfo) error { return os.Symlink(l.Target, p) }
func (PosixOps) RemoveLink(p string) error           { return os.Remove(p) }
