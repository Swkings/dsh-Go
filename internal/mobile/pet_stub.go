//go:build !android || !cgo

package mobile

func PetControl(string, []byte, []byte) PetStatus { return PetStatus{} }
