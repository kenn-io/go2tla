package dep

import "unsafe"

func rowAt(p uintptr) *Row { return *(**Row)(unsafe.Pointer(&p)) }
