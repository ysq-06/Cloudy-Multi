//go:build !darwin

package sessionfile

// Preferred is false where the keychain keeps its access across updates.
func Preferred() bool { return false }
