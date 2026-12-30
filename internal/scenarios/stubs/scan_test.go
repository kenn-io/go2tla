package stubs

import "testing"

func TestScanIntoField(t *testing.T) {
	one((*box).scanField, nil, "Nine", nine).Verify(t, "")
	one((*box).scanField, nil, "Five", five).ExpectViolation(t, "", "Five")
}

func TestFieldOfImportedRecord(t *testing.T) {
	one((*box).localField, nil, "Nine", nine).Verify(t, "")
	one((*box).localField, nil, "Five", five).ExpectViolation(t, "", "Five")
}
