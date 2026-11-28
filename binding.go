package gviper

import (
	"fmt"
	"reflect"

	"github.com/mitchellh/mapstructure"
	"github.com/spf13/viper"
)

type binding struct {
	data     any
	options  []viper.DecoderConfigOption
	defaults reflect.Value
}

func newBinding(data any, tag string, options []viper.DecoderConfigOption) *binding {
	if data == nil {
		return nil
	}
	return &binding{data: data, options: append([]viper.DecoderConfigOption{
		func(dc *mapstructure.DecoderConfig) { dc.TagName = tag },
	}, options...)}
}

func (b *binding) decode(v *viper.Viper, options []viper.DecoderConfigOption) error {
	ptr := reflect.ValueOf(b.data)
	if ptr.Kind() != reflect.Ptr || ptr.IsNil() {
		return fmt.Errorf("expected a non-nil pointer, got %T", b.data)
	}
	dst := ptr.Elem()
	if !b.defaults.IsValid() {
		b.defaults = reflect.New(dst.Type()).Elem()
		b.defaults.Set(make(copies).clone(dst))
	}
	next := reflect.New(dst.Type())
	next.Elem().Set(make(copies).clone(b.defaults))
	if err := v.Unmarshal(next.Interface(), append(options, b.options...)...); err != nil {
		return err
	}
	dst.Set(next.Elem())
	return nil
}

type reference struct {
	typ reflect.Type
	ptr uintptr
	len int
}

type copies map[reference]reflect.Value

// mapstructure updates nested pointers, maps and slices in place. Copy the
// exported configuration data, retaining opaque values such as time.Time.
func (seen copies) clone(src reflect.Value) reflect.Value {
	var key reference
	switch src.Kind() {
	case reflect.Ptr, reflect.Map, reflect.Slice:
		if src.IsNil() {
			return src
		}
		key = reference{typ: src.Type(), ptr: src.Pointer()}
		if src.Kind() == reflect.Slice {
			key.len = src.Len()
		}
		if dst, ok := seen[key]; ok {
			return dst
		}
	}
	switch src.Kind() {
	case reflect.Ptr:
		dst := reflect.New(src.Type().Elem())
		seen[key] = dst
		dst.Elem().Set(seen.clone(src.Elem()))
		return dst
	case reflect.Map:
		dst := reflect.MakeMapWithSize(src.Type(), src.Len())
		seen[key] = dst
		iter := src.MapRange()
		for iter.Next() {
			dst.SetMapIndex(iter.Key(), seen.clone(iter.Value()))
		}
		return dst
	case reflect.Slice:
		dst := reflect.MakeSlice(src.Type(), src.Len(), src.Len())
		seen[key] = dst
		for i := 0; i < src.Len(); i++ {
			dst.Index(i).Set(seen.clone(src.Index(i)))
		}
		return dst
	case reflect.Array:
		dst := reflect.New(src.Type()).Elem()
		for i := 0; i < src.Len(); i++ {
			dst.Index(i).Set(seen.clone(src.Index(i)))
		}
		return dst
	case reflect.Struct:
		dst := reflect.New(src.Type()).Elem()
		dst.Set(src)
		for i := 0; i < src.NumField(); i++ {
			if dst.Field(i).CanSet() {
				dst.Field(i).Set(seen.clone(src.Field(i)))
			}
		}
		return dst
	case reflect.Interface:
		if !src.IsNil() {
			dst := reflect.New(src.Type()).Elem()
			dst.Set(seen.clone(src.Elem()))
			return dst
		}
	}
	return src
}
