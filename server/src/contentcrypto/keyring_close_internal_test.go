package contentcrypto

import (
	"bytes"
	"encoding/base64"
	"reflect"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// keyBuffers collects every byte buffer reachable from v, aliasing the original memory,
// so that a test can observe whether key bytes were overwritten in place.
func keyBuffers(v reflect.Value, out *[][]byte, seen map[uintptr]bool) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() || seen[v.Pointer()] {
			return
		}
		seen[v.Pointer()] = true
		keyBuffers(v.Elem(), out, seen)
	case reflect.Interface:
		if !v.IsNil() {
			keyBuffers(v.Elem(), out, seen)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			keyBuffers(v.Field(i), out, seen)
		}
	case reflect.Slice:
		if v.Len() == 0 {
			return
		}
		if v.Type().Elem().Kind() == reflect.Uint8 {
			*out = append(*out, unsafe.Slice((*byte)(unsafe.Pointer(v.Pointer())), v.Len()))
			return
		}
		for i := range v.Len() {
			keyBuffers(v.Index(i), out, seen)
		}
	case reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			if v.CanAddr() && v.Len() > 0 {
				*out = append(*out, unsafe.Slice((*byte)(unsafe.Pointer(v.UnsafeAddr())), v.Len()))
			}
			return
		}
		for i := range v.Len() {
			keyBuffers(v.Index(i), out, seen)
		}
	case reflect.Map:
		iter := v.MapRange()
		for iter.Next() {
			keyBuffers(iter.Key(), out, seen)
			keyBuffers(iter.Value(), out, seen)
		}
	default:
	}
}

func TestKeyring_CloseOverwritesKeyBytesWithZeros(t *testing.T) {
	key1 := bytes.Repeat([]byte{0x5a, 0xc3, 0x17, 0x9e}, 8)
	key2 := bytes.Repeat([]byte{0x21, 0xb4, 0x6f, 0xd8}, 8)
	k, err := ParseKeyring("1:"+base64.StdEncoding.EncodeToString(key1)+",2:"+base64.StdEncoding.EncodeToString(key2), "2")
	require.NoError(t, err)

	var buffers [][]byte
	keyBuffers(reflect.ValueOf(k), &buffers, map[uintptr]bool{})

	type location struct {
		buf    []byte
		offset int
	}
	var held []location
	for _, key := range [][]byte{key1, key2} {
		found := false
		for _, buf := range buffers {
			if i := bytes.Index(buf, key); i >= 0 {
				held = append(held, location{buf: buf, offset: i})
				found = true
			}
		}
		require.True(t, found, "the keyring must hold its keys as byte buffers that Close can overwrite")
	}

	k.Close()

	for _, loc := range held {
		assert.Equal(t, make([]byte, 32), loc.buf[loc.offset:loc.offset+32], "key bytes must be overwritten with zeros")
	}
}
