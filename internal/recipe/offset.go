package recipe

import "unsafe"

// offset returns where part begins inside of whole. part is a slice of whole that is not
// empty, as the callback of regexp.ReplaceAllStringFunc receives it.
func offset(whole, part string) int {
	return int(uintptr(unsafe.Pointer(unsafe.StringData(part))) - uintptr(unsafe.Pointer(unsafe.StringData(whole))))
}
