package logs

import "os"

// MaxLogBytes is the size cap for hot append logs (proxy, clipboard, hostexec,
// msb telemetry). Rotation keeps one .1 generation, so each file is bounded at
// 2x MaxLogBytes.
const MaxLogBytes int64 = 5 * 1024 * 1024

// RotateIfLarge renames path to path+".1" once path exceeds maxBytes, replacing
// any previous .1 generation. Missing files are a no-op; failures degrade to
// leaving the file untouched so logging never breaks the caller.
func RotateIfLarge(path string, maxBytes int64) {
	if maxBytes <= 0 {
		return
	}
	st, err := os.Stat(path)
	if err != nil || st.Size() <= maxBytes {
		return
	}
	_ = os.Rename(path, path+".1") //nolint:errcheck // rotation is best-effort, logging never breaks the caller
}
