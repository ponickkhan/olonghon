//go:build !darwin && !linux

package embedded

// Persistent mode requires tested private permissions and crash-released locks.
func lockHistory(string) (func() error, error) { return nil, errStorage }
