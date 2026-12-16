//go:build !darwin

package recorder

func installedRex(*string, string) (rexNative, error) { return rexNative{}, errLocalRex }
