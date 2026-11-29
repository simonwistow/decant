package testcellar

import (
	"reflect"
	"testing"
)

// TestEverythingIsSet fails when a field is added to the model but not to
// the Full fixture. Without this, a storage backend could silently drop the
// new field and the lossless tests would still pass.
func TestEverythingIsSet(t *testing.T) {
	c := Full()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	p, w, b := Everything()
	checkSet(t, "Producer", reflect.ValueOf(*c.Producer(p)))
	checkSet(t, "Wine", reflect.ValueOf(*c.Wine(w)))
	checkSet(t, "Bottle", reflect.ValueOf(*c.Bottle(b)))
}

func checkSet(t *testing.T, path string, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			t.Errorf("%s is nil", path)
			return
		}
		checkSet(t, path, v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if f.IsExported() {
				checkSet(t, path+"."+f.Name, v.Field(i))
			}
		}
	case reflect.Slice, reflect.Map:
		if v.Len() == 0 {
			t.Errorf("%s is empty", path)
			return
		}
		if v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Struct {
			// Every field must be set in at least the first element.
			checkSet(t, path+"[0]", v.Index(0))
		}
		if v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Pointer {
			checkSet(t, path+"[0]", v.Index(0))
		}
	default:
		if v.IsZero() {
			t.Errorf("%s is zero", path)
		}
	}
}
