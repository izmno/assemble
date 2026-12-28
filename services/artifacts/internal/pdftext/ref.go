package pdftext

import (
	"reflect"
	"unsafe"

	"github.com/ledongthuc/pdf"
)

// objectRef reads the object number from a resolved PDF value so graph
// walks can skip objects they have already counted.
func objectRef(v pdf.Value) (uint32, uint16) {
	vp := reflect.ValueOf(&v).Elem()
	ptr := vp.FieldByName("ptr")
	if !ptr.IsValid() {
		return 0, 0
	}
	idField := ptr.FieldByName("id")
	genField := ptr.FieldByName("gen")
	if !idField.IsValid() || !genField.IsValid() || !idField.CanAddr() || !genField.CanAddr() {
		return 0, 0
	}
	id := *(*uint32)(unsafe.Pointer(idField.UnsafeAddr()))
	gen := *(*uint16)(unsafe.Pointer(genField.UnsafeAddr()))
	return id, gen
}
