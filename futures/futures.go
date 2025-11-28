package futures

// #include <futures.h>
// #cgo LDFLAGS: -L${SRCDIR} -luniffi_fixtures -ldl -lm
import "C"

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"runtime"
	"runtime/cgo"
	"sync"
	"sync/atomic"
	"unsafe"
)

// This is needed, because as of go 1.24
// type RustBuffer C.RustBuffer cannot have methods,
// RustBuffer is treated as non-local type
type GoRustBuffer struct {
	inner C.RustBuffer
}

type RustBufferI interface {
	AsReader() *bytes.Reader
	Free()
	ToGoBytes() []byte
	Data() unsafe.Pointer
	Len() uint64
	Capacity() uint64
}

func RustBufferFromExternal(b RustBufferI) GoRustBuffer {
	return GoRustBuffer{
		inner: C.RustBuffer{
			capacity: C.uint64_t(b.Capacity()),
			len:      C.uint64_t(b.Len()),
			data:     (*C.uchar)(b.Data()),
		},
	}
}

func (cb GoRustBuffer) Capacity() uint64 {
	return uint64(cb.inner.capacity)
}

func (cb GoRustBuffer) Len() uint64 {
	return uint64(cb.inner.len)
}

func (cb GoRustBuffer) Data() unsafe.Pointer {
	return unsafe.Pointer(cb.inner.data)
}

func (cb GoRustBuffer) AsReader() *bytes.Reader {
	b := unsafe.Slice((*byte)(cb.inner.data), C.uint64_t(cb.inner.len))
	return bytes.NewReader(b)
}

func (cb GoRustBuffer) Free() {
	rustCall(func(status *C.RustCallStatus) bool {
		C.ffi_uniffi_futures_rustbuffer_free(cb.inner, status)
		return false
	})
}

func (cb GoRustBuffer) ToGoBytes() []byte {
	return C.GoBytes(unsafe.Pointer(cb.inner.data), C.int(cb.inner.len))
}

func stringToRustBuffer(str string) C.RustBuffer {
	return bytesToRustBuffer([]byte(str))
}

func bytesToRustBuffer(b []byte) C.RustBuffer {
	if len(b) == 0 {
		return C.RustBuffer{}
	}
	// We can pass the pointer along here, as it is pinned
	// for the duration of this call
	foreign := C.ForeignBytes{
		len:  C.int(len(b)),
		data: (*C.uchar)(unsafe.Pointer(&b[0])),
	}

	return rustCall(func(status *C.RustCallStatus) C.RustBuffer {
		return C.ffi_uniffi_futures_rustbuffer_from_bytes(foreign, status)
	})
}

type BufLifter[GoType any] interface {
	Lift(value RustBufferI) GoType
}

type BufLowerer[GoType any] interface {
	Lower(value GoType) C.RustBuffer
}

type BufReader[GoType any] interface {
	Read(reader io.Reader) GoType
}

type BufWriter[GoType any] interface {
	Write(writer io.Writer, value GoType)
}

func LowerIntoRustBuffer[GoType any](bufWriter BufWriter[GoType], value GoType) C.RustBuffer {
	// This might be not the most efficient way but it does not require knowing allocation size
	// beforehand
	var buffer bytes.Buffer
	bufWriter.Write(&buffer, value)

	bytes, err := io.ReadAll(&buffer)
	if err != nil {
		panic(fmt.Errorf("reading written data: %w", err))
	}
	return bytesToRustBuffer(bytes)
}

func LiftFromRustBuffer[GoType any](bufReader BufReader[GoType], rbuf RustBufferI) GoType {
	defer rbuf.Free()
	reader := rbuf.AsReader()
	item := bufReader.Read(reader)
	if reader.Len() > 0 {
		// TODO: Remove this
		leftover, _ := io.ReadAll(reader)
		panic(fmt.Errorf("Junk remaining in buffer after lifting: %s", string(leftover)))
	}
	return item
}

func rustCallWithError[E any, U any](converter BufReader[*E], callback func(*C.RustCallStatus) U) (U, *E) {
	var status C.RustCallStatus
	returnValue := callback(&status)
	err := checkCallStatus(converter, status)
	return returnValue, err
}

func checkCallStatus[E any](converter BufReader[*E], status C.RustCallStatus) *E {
	switch status.code {
	case 0:
		return nil
	case 1:
		return LiftFromRustBuffer(converter, GoRustBuffer{inner: status.errorBuf})
	case 2:
		// when the rust code sees a panic, it tries to construct a rustBuffer
		// with the message.  but if that code panics, then it just sends back
		// an empty buffer.
		if status.errorBuf.len > 0 {
			panic(fmt.Errorf("%s", FfiConverterStringINSTANCE.Lift(GoRustBuffer{inner: status.errorBuf})))
		} else {
			panic(fmt.Errorf("Rust panicked while handling Rust panic"))
		}
	default:
		panic(fmt.Errorf("unknown status code: %d", status.code))
	}
}

func checkCallStatusUnknown(status C.RustCallStatus) error {
	switch status.code {
	case 0:
		return nil
	case 1:
		panic(fmt.Errorf("function not returning an error returned an error"))
	case 2:
		// when the rust code sees a panic, it tries to construct a C.RustBuffer
		// with the message.  but if that code panics, then it just sends back
		// an empty buffer.
		if status.errorBuf.len > 0 {
			panic(fmt.Errorf("%s", FfiConverterStringINSTANCE.Lift(GoRustBuffer{
				inner: status.errorBuf,
			})))
		} else {
			panic(fmt.Errorf("Rust panicked while handling Rust panic"))
		}
	default:
		return fmt.Errorf("unknown status code: %d", status.code)
	}
}

func rustCall[U any](callback func(*C.RustCallStatus) U) U {
	returnValue, err := rustCallWithError[error](nil, callback)
	if err != nil {
		panic(err)
	}
	return returnValue
}

type NativeError interface {
	AsError() error
}

func writeInt8(writer io.Writer, value int8) {
	if err := binary.Write(writer, binary.BigEndian, value); err != nil {
		panic(err)
	}
}

func writeUint8(writer io.Writer, value uint8) {
	if err := binary.Write(writer, binary.BigEndian, value); err != nil {
		panic(err)
	}
}

func writeInt16(writer io.Writer, value int16) {
	if err := binary.Write(writer, binary.BigEndian, value); err != nil {
		panic(err)
	}
}

func writeUint16(writer io.Writer, value uint16) {
	if err := binary.Write(writer, binary.BigEndian, value); err != nil {
		panic(err)
	}
}

func writeInt32(writer io.Writer, value int32) {
	if err := binary.Write(writer, binary.BigEndian, value); err != nil {
		panic(err)
	}
}

func writeUint32(writer io.Writer, value uint32) {
	if err := binary.Write(writer, binary.BigEndian, value); err != nil {
		panic(err)
	}
}

func writeInt64(writer io.Writer, value int64) {
	if err := binary.Write(writer, binary.BigEndian, value); err != nil {
		panic(err)
	}
}

func writeUint64(writer io.Writer, value uint64) {
	if err := binary.Write(writer, binary.BigEndian, value); err != nil {
		panic(err)
	}
}

func writeFloat32(writer io.Writer, value float32) {
	if err := binary.Write(writer, binary.BigEndian, value); err != nil {
		panic(err)
	}
}

func writeFloat64(writer io.Writer, value float64) {
	if err := binary.Write(writer, binary.BigEndian, value); err != nil {
		panic(err)
	}
}

func readInt8(reader io.Reader) int8 {
	var result int8
	if err := binary.Read(reader, binary.BigEndian, &result); err != nil {
		panic(err)
	}
	return result
}

func readUint8(reader io.Reader) uint8 {
	var result uint8
	if err := binary.Read(reader, binary.BigEndian, &result); err != nil {
		panic(err)
	}
	return result
}

func readInt16(reader io.Reader) int16 {
	var result int16
	if err := binary.Read(reader, binary.BigEndian, &result); err != nil {
		panic(err)
	}
	return result
}

func readUint16(reader io.Reader) uint16 {
	var result uint16
	if err := binary.Read(reader, binary.BigEndian, &result); err != nil {
		panic(err)
	}
	return result
}

func readInt32(reader io.Reader) int32 {
	var result int32
	if err := binary.Read(reader, binary.BigEndian, &result); err != nil {
		panic(err)
	}
	return result
}

func readUint32(reader io.Reader) uint32 {
	var result uint32
	if err := binary.Read(reader, binary.BigEndian, &result); err != nil {
		panic(err)
	}
	return result
}

func readInt64(reader io.Reader) int64 {
	var result int64
	if err := binary.Read(reader, binary.BigEndian, &result); err != nil {
		panic(err)
	}
	return result
}

func readUint64(reader io.Reader) uint64 {
	var result uint64
	if err := binary.Read(reader, binary.BigEndian, &result); err != nil {
		panic(err)
	}
	return result
}

func readFloat32(reader io.Reader) float32 {
	var result float32
	if err := binary.Read(reader, binary.BigEndian, &result); err != nil {
		panic(err)
	}
	return result
}

func readFloat64(reader io.Reader) float64 {
	var result float64
	if err := binary.Read(reader, binary.BigEndian, &result); err != nil {
		panic(err)
	}
	return result
}

func init() {

	FfiConverterAsyncParserINSTANCE.register()
	uniffiCheckChecksums()
}

func uniffiCheckChecksums() {
	// Get the bindings contract version from our ComponentInterface
	bindingsContractVersion := 26
	// Get the scaffolding contract version by calling the into the dylib
	scaffoldingContractVersion := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint32_t {
		return C.ffi_uniffi_futures_uniffi_contract_version()
	})
	if bindingsContractVersion != int(scaffoldingContractVersion) {
		// If this happens try cleaning and rebuilding your project
		panic("futures: UniFFI contract version mismatch")
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_always_ready()
		})
		if checksum != 42784 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_always_ready: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_as_string_using_trait()
		})
		if checksum != 57132 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_as_string_using_trait: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_async_maybe_new_megaphone()
		})
		if checksum != 57660 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_async_maybe_new_megaphone: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_async_new_megaphone()
		})
		if checksum != 13250 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_async_new_megaphone: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_broken_sleep()
		})
		if checksum != 63103 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_broken_sleep: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_cancel_delay_using_trait()
		})
		if checksum != 800 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_cancel_delay_using_trait: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_create_timer_future()
		})
		if checksum != 5891 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_create_timer_future: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_delay_using_trait()
		})
		if checksum != 18130 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_delay_using_trait: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_fallible_me()
		})
		if checksum != 38752 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_fallible_me: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_fallible_struct()
		})
		if checksum != 65481 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_fallible_struct: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_get_say_after_traits()
		})
		if checksum != 24943 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_get_say_after_traits: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_get_say_after_udl_traits()
		})
		if checksum != 49244 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_get_say_after_udl_traits: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_greet()
		})
		if checksum != 50094 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_greet: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_new_megaphone_sync()
		})
		if checksum != 13974 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_new_megaphone_sync: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_new_my_record()
		})
		if checksum != 58856 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_new_my_record: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_say()
		})
		if checksum != 10766 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_say: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_say_after()
		})
		if checksum != 42943 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_say_after: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_say_after_with_megaphone()
		})
		if checksum != 22626 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_say_after_with_megaphone: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_say_after_with_tokio()
		})
		if checksum != 54462 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_say_after_with_tokio: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_sleep()
		})
		if checksum != 9742 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_sleep: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_sleep_no_return()
		})
		if checksum != 48287 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_sleep_no_return: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_try_delay_using_trait()
		})
		if checksum != 9784 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_try_delay_using_trait: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_try_from_string_using_trait()
		})
		if checksum != 28005 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_try_from_string_using_trait: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_use_shared_resource()
		})
		if checksum != 63057 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_use_shared_resource: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_func_void()
		})
		if checksum != 46382 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_func_void: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_method_sayafterudltrait_say_after()
		})
		if checksum != 61825 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_method_sayafterudltrait_say_after: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_method_udlmegaphone_say_after()
		})
		if checksum != 44908 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_method_udlmegaphone_say_after: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_method_asyncparser_as_string()
		})
		if checksum != 48468 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_method_asyncparser_as_string: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_method_asyncparser_try_from_string()
		})
		if checksum != 9404 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_method_asyncparser_try_from_string: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_method_asyncparser_delay()
		})
		if checksum != 37680 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_method_asyncparser_delay: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_method_asyncparser_try_delay()
		})
		if checksum != 58627 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_method_asyncparser_try_delay: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_method_megaphone_fallible_me()
		})
		if checksum != 58656 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_method_megaphone_fallible_me: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_method_megaphone_say_after()
		})
		if checksum != 28597 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_method_megaphone_say_after: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_method_megaphone_say_after_with_tokio()
		})
		if checksum != 13955 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_method_megaphone_say_after_with_tokio: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_method_megaphone_say_now()
		})
		if checksum != 7134 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_method_megaphone_say_now: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_method_megaphone_silence()
		})
		if checksum != 10995 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_method_megaphone_silence: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_method_sayaftertrait_say_after()
		})
		if checksum != 28425 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_method_sayaftertrait_say_after: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_constructor_udlmegaphone_new()
		})
		if checksum != 33117 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_constructor_udlmegaphone_new: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_constructor_udlmegaphone_secondary()
		})
		if checksum != 60023 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_constructor_udlmegaphone_secondary: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_constructor_falliblemegaphone_new()
		})
		if checksum != 40979 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_constructor_falliblemegaphone_new: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_constructor_megaphone_new()
		})
		if checksum != 60950 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_constructor_megaphone_new: UniFFI API checksum mismatch")
		}
	}
	{
		checksum := rustCall(func(_uniffiStatus *C.RustCallStatus) C.uint16_t {
			return C.uniffi_uniffi_futures_checksum_constructor_megaphone_secondary()
		})
		if checksum != 4975 {
			// If this happens try cleaning and rebuilding your project
			panic("futures: uniffi_uniffi_futures_checksum_constructor_megaphone_secondary: UniFFI API checksum mismatch")
		}
	}
}

type FfiConverterUint8 struct{}

var FfiConverterUint8INSTANCE = FfiConverterUint8{}

func (FfiConverterUint8) Lower(value uint8) C.uint8_t {
	return C.uint8_t(value)
}

func (FfiConverterUint8) Write(writer io.Writer, value uint8) {
	writeUint8(writer, value)
}

func (FfiConverterUint8) Lift(value C.uint8_t) uint8 {
	return uint8(value)
}

func (FfiConverterUint8) Read(reader io.Reader) uint8 {
	return readUint8(reader)
}

type FfiDestroyerUint8 struct{}

func (FfiDestroyerUint8) Destroy(_ uint8) {}

type FfiConverterUint16 struct{}

var FfiConverterUint16INSTANCE = FfiConverterUint16{}

func (FfiConverterUint16) Lower(value uint16) C.uint16_t {
	return C.uint16_t(value)
}

func (FfiConverterUint16) Write(writer io.Writer, value uint16) {
	writeUint16(writer, value)
}

func (FfiConverterUint16) Lift(value C.uint16_t) uint16 {
	return uint16(value)
}

func (FfiConverterUint16) Read(reader io.Reader) uint16 {
	return readUint16(reader)
}

type FfiDestroyerUint16 struct{}

func (FfiDestroyerUint16) Destroy(_ uint16) {}

type FfiConverterUint32 struct{}

var FfiConverterUint32INSTANCE = FfiConverterUint32{}

func (FfiConverterUint32) Lower(value uint32) C.uint32_t {
	return C.uint32_t(value)
}

func (FfiConverterUint32) Write(writer io.Writer, value uint32) {
	writeUint32(writer, value)
}

func (FfiConverterUint32) Lift(value C.uint32_t) uint32 {
	return uint32(value)
}

func (FfiConverterUint32) Read(reader io.Reader) uint32 {
	return readUint32(reader)
}

type FfiDestroyerUint32 struct{}

func (FfiDestroyerUint32) Destroy(_ uint32) {}

type FfiConverterInt32 struct{}

var FfiConverterInt32INSTANCE = FfiConverterInt32{}

func (FfiConverterInt32) Lower(value int32) C.int32_t {
	return C.int32_t(value)
}

func (FfiConverterInt32) Write(writer io.Writer, value int32) {
	writeInt32(writer, value)
}

func (FfiConverterInt32) Lift(value C.int32_t) int32 {
	return int32(value)
}

func (FfiConverterInt32) Read(reader io.Reader) int32 {
	return readInt32(reader)
}

type FfiDestroyerInt32 struct{}

func (FfiDestroyerInt32) Destroy(_ int32) {}

type FfiConverterBool struct{}

var FfiConverterBoolINSTANCE = FfiConverterBool{}

func (FfiConverterBool) Lower(value bool) C.int8_t {
	if value {
		return C.int8_t(1)
	}
	return C.int8_t(0)
}

func (FfiConverterBool) Write(writer io.Writer, value bool) {
	if value {
		writeInt8(writer, 1)
	} else {
		writeInt8(writer, 0)
	}
}

func (FfiConverterBool) Lift(value C.int8_t) bool {
	return value != 0
}

func (FfiConverterBool) Read(reader io.Reader) bool {
	return readInt8(reader) != 0
}

type FfiDestroyerBool struct{}

func (FfiDestroyerBool) Destroy(_ bool) {}

type FfiConverterString struct{}

var FfiConverterStringINSTANCE = FfiConverterString{}

func (FfiConverterString) Lift(rb RustBufferI) string {
	defer rb.Free()
	reader := rb.AsReader()
	b, err := io.ReadAll(reader)
	if err != nil {
		panic(fmt.Errorf("reading reader: %w", err))
	}
	return string(b)
}

func (FfiConverterString) Read(reader io.Reader) string {
	length := readInt32(reader)
	buffer := make([]byte, length)
	read_length, err := reader.Read(buffer)
	if err != nil && err != io.EOF {
		panic(err)
	}
	if read_length != int(length) {
		panic(fmt.Errorf("bad read length when reading string, expected %d, read %d", length, read_length))
	}
	return string(buffer)
}

func (FfiConverterString) Lower(value string) C.RustBuffer {
	return stringToRustBuffer(value)
}

func (FfiConverterString) Write(writer io.Writer, value string) {
	if len(value) > math.MaxInt32 {
		panic("String is too large to fit into Int32")
	}

	writeInt32(writer, int32(len(value)))
	write_length, err := io.WriteString(writer, value)
	if err != nil {
		panic(err)
	}
	if write_length != len(value) {
		panic(fmt.Errorf("bad write length when writing string, expected %d, written %d", len(value), write_length))
	}
}

type FfiDestroyerString struct{}

func (FfiDestroyerString) Destroy(_ string) {}

// Below is an implementation of synchronization requirements outlined in the link.
// https://github.com/mozilla/uniffi-rs/blob/0dc031132d9493ca812c3af6e7dd60ad2ea95bf0/uniffi_bindgen/src/bindings/kotlin/templates/ObjectRuntime.kt#L31

type FfiObject struct {
	pointer       unsafe.Pointer
	callCounter   atomic.Int64
	cloneFunction func(unsafe.Pointer, *C.RustCallStatus) unsafe.Pointer
	freeFunction  func(unsafe.Pointer, *C.RustCallStatus)
	destroyed     atomic.Bool
}

func newFfiObject(
	pointer unsafe.Pointer,
	cloneFunction func(unsafe.Pointer, *C.RustCallStatus) unsafe.Pointer,
	freeFunction func(unsafe.Pointer, *C.RustCallStatus),
) FfiObject {
	return FfiObject{
		pointer:       pointer,
		cloneFunction: cloneFunction,
		freeFunction:  freeFunction,
	}
}

func (ffiObject *FfiObject) incrementPointer(debugName string) unsafe.Pointer {
	for {
		counter := ffiObject.callCounter.Load()
		if counter <= -1 {
			panic(fmt.Errorf("%v object has already been destroyed", debugName))
		}
		if counter == math.MaxInt64 {
			panic(fmt.Errorf("%v object call counter would overflow", debugName))
		}
		if ffiObject.callCounter.CompareAndSwap(counter, counter+1) {
			break
		}
	}

	return rustCall(func(status *C.RustCallStatus) unsafe.Pointer {
		return ffiObject.cloneFunction(ffiObject.pointer, status)
	})
}

func (ffiObject *FfiObject) decrementPointer() {
	if ffiObject.callCounter.Add(-1) == -1 {
		ffiObject.freeRustArcPtr()
	}
}

func (ffiObject *FfiObject) destroy() {
	if ffiObject.destroyed.CompareAndSwap(false, true) {
		if ffiObject.callCounter.Add(-1) == -1 {
			ffiObject.freeRustArcPtr()
		}
	}
}

func (ffiObject *FfiObject) freeRustArcPtr() {
	rustCall(func(status *C.RustCallStatus) int32 {
		ffiObject.freeFunction(ffiObject.pointer, status)
		return 0
	})
}

type AsyncParser interface {
	AsString(delayMs int32, value int32) string
	TryFromString(delayMs int32, value string) (int32, error)
	Delay(delayMs int32)
	TryDelay(delayMs string) error
}
type AsyncParserImpl struct {
	ffiObject FfiObject
}

func (_self *AsyncParserImpl) AsString(delayMs int32, value int32) string {
	_pointer := _self.ffiObject.incrementPointer("AsyncParser")
	defer _self.ffiObject.decrementPointer()
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) string {
			return FfiConverterStringINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_method_asyncparser_as_string(
			_pointer, FfiConverterInt32INSTANCE.Lower(delayMs), FfiConverterInt32INSTANCE.Lower(value)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}

func (_self *AsyncParserImpl) TryFromString(delayMs int32, value string) (int32, error) {
	_pointer := _self.ffiObject.incrementPointer("AsyncParser")
	defer _self.ffiObject.decrementPointer()
	res, err := uniffiRustCallAsync[ParserError](
		FfiConverterParserErrorINSTANCE,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) C.int32_t {
			res := C.ffi_uniffi_futures_rust_future_complete_i32(handle, status)
			return res
		},
		// liftFn
		func(ffi C.int32_t) int32 {
			return FfiConverterInt32INSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_method_asyncparser_try_from_string(
			_pointer, FfiConverterInt32INSTANCE.Lower(delayMs), FfiConverterStringINSTANCE.Lower(value)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_i32(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_i32(handle)
		},
	)

	return res, err
}

func (_self *AsyncParserImpl) Delay(delayMs int32) {
	_pointer := _self.ffiObject.incrementPointer("AsyncParser")
	defer _self.ffiObject.decrementPointer()
	uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) struct{} {
			C.ffi_uniffi_futures_rust_future_complete_void(handle, status)
			return struct{}{}
		},
		// liftFn
		func(_ struct{}) struct{} { return struct{}{} },
		C.uniffi_uniffi_futures_fn_method_asyncparser_delay(
			_pointer, FfiConverterInt32INSTANCE.Lower(delayMs)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_void(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_void(handle)
		},
	)

}

func (_self *AsyncParserImpl) TryDelay(delayMs string) error {
	_pointer := _self.ffiObject.incrementPointer("AsyncParser")
	defer _self.ffiObject.decrementPointer()
	_, err := uniffiRustCallAsync[ParserError](
		FfiConverterParserErrorINSTANCE,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) struct{} {
			C.ffi_uniffi_futures_rust_future_complete_void(handle, status)
			return struct{}{}
		},
		// liftFn
		func(_ struct{}) struct{} { return struct{}{} },
		C.uniffi_uniffi_futures_fn_method_asyncparser_try_delay(
			_pointer, FfiConverterStringINSTANCE.Lower(delayMs)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_void(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_void(handle)
		},
	)

	return err
}
func (object *AsyncParserImpl) Destroy() {
	runtime.SetFinalizer(object, nil)
	object.ffiObject.destroy()
}

type FfiConverterAsyncParser struct {
	handleMap *concurrentHandleMap[AsyncParser]
}

var FfiConverterAsyncParserINSTANCE = FfiConverterAsyncParser{
	handleMap: newConcurrentHandleMap[AsyncParser](),
}

func (c FfiConverterAsyncParser) Lift(pointer unsafe.Pointer) AsyncParser {
	result := &AsyncParserImpl{
		newFfiObject(
			pointer,
			func(pointer unsafe.Pointer, status *C.RustCallStatus) unsafe.Pointer {
				return C.uniffi_uniffi_futures_fn_clone_asyncparser(pointer, status)
			},
			func(pointer unsafe.Pointer, status *C.RustCallStatus) {
				C.uniffi_uniffi_futures_fn_free_asyncparser(pointer, status)
			},
		),
	}
	runtime.SetFinalizer(result, (*AsyncParserImpl).Destroy)
	return result
}

func (c FfiConverterAsyncParser) Read(reader io.Reader) AsyncParser {
	return c.Lift(unsafe.Pointer(uintptr(readUint64(reader))))
}

func (c FfiConverterAsyncParser) Lower(value AsyncParser) unsafe.Pointer {
	// TODO: this is bad - all synchronization from ObjectRuntime.go is discarded here,
	// because the pointer will be decremented immediately after this function returns,
	// and someone will be left holding onto a non-locked pointer.
	pointer := unsafe.Pointer(uintptr(c.handleMap.insert(value)))
	return pointer

}

func (c FfiConverterAsyncParser) Write(writer io.Writer, value AsyncParser) {
	writeUint64(writer, uint64(uintptr(c.Lower(value))))
}

type FfiDestroyerAsyncParser struct{}

func (_ FfiDestroyerAsyncParser) Destroy(value AsyncParser) {
	if val, ok := value.(*AsyncParserImpl); ok {
		val.Destroy()
	} else {
		panic("Expected *AsyncParserImpl")
	}
}

type uniffiCallbackResult C.int8_t

const (
	uniffiIdxCallbackFree               uniffiCallbackResult = 0
	uniffiCallbackResultSuccess         uniffiCallbackResult = 0
	uniffiCallbackResultError           uniffiCallbackResult = 1
	uniffiCallbackUnexpectedResultError uniffiCallbackResult = 2
	uniffiCallbackCancelled             uniffiCallbackResult = 3
)

type concurrentHandleMap[T any] struct {
	handles       map[uint64]T
	currentHandle uint64
	lock          sync.RWMutex
}

func newConcurrentHandleMap[T any]() *concurrentHandleMap[T] {
	return &concurrentHandleMap[T]{
		handles: map[uint64]T{},
	}
}

func (cm *concurrentHandleMap[T]) insert(obj T) uint64 {
	cm.lock.Lock()
	defer cm.lock.Unlock()

	cm.currentHandle = cm.currentHandle + 1
	cm.handles[cm.currentHandle] = obj
	return cm.currentHandle
}

func (cm *concurrentHandleMap[T]) remove(handle uint64) {
	cm.lock.Lock()
	defer cm.lock.Unlock()

	delete(cm.handles, handle)
}

func (cm *concurrentHandleMap[T]) tryGet(handle uint64) (T, bool) {
	cm.lock.RLock()
	defer cm.lock.RUnlock()

	val, ok := cm.handles[handle]
	return val, ok
}

//export uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserMethod0
func uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserMethod0(uniffiHandle C.uint64_t, delayMs C.int32_t, value C.int32_t, uniffiFutureCallback C.UniffiForeignFutureCompleteRustBuffer, uniffiCallbackData C.uint64_t, uniffiOutReturn *C.UniffiForeignFuture) {
	handle := uint64(uniffiHandle)
	uniffiObj, ok := FfiConverterAsyncParserINSTANCE.handleMap.tryGet(handle)
	if !ok {
		panic(fmt.Errorf("no callback in handle map: %d", handle))
	}

	result := make(chan C.UniffiForeignFutureStructRustBuffer, 1)
	cancel := make(chan struct{}, 1)
	guardHandle := cgo.NewHandle(cancel)
	*uniffiOutReturn = C.UniffiForeignFuture{
		handle: C.uint64_t(guardHandle),
		free:   C.UniffiForeignFutureFree(C.futures_uniffiFreeGorutine),
	}

	// Wait for compleation or cancel
	go func() {
		select {
		case <-cancel:
		case res := <-result:
			C.call_UniffiForeignFutureCompleteRustBuffer(uniffiFutureCallback, uniffiCallbackData, res)
		}
	}()

	// Eval callback asynchroniously
	go func() {
		asyncResult := &C.UniffiForeignFutureStructRustBuffer{}
		uniffiOutReturn := &asyncResult.returnValue
		defer func() {
			result <- *asyncResult
		}()

		res :=
			uniffiObj.AsString(
				FfiConverterInt32INSTANCE.Lift(delayMs),
				FfiConverterInt32INSTANCE.Lift(value),
			)

		*uniffiOutReturn = FfiConverterStringINSTANCE.Lower(res)
	}()
}

//export uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserMethod1
func uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserMethod1(uniffiHandle C.uint64_t, delayMs C.int32_t, value C.RustBuffer, uniffiFutureCallback C.UniffiForeignFutureCompleteI32, uniffiCallbackData C.uint64_t, uniffiOutReturn *C.UniffiForeignFuture) {
	handle := uint64(uniffiHandle)
	uniffiObj, ok := FfiConverterAsyncParserINSTANCE.handleMap.tryGet(handle)
	if !ok {
		panic(fmt.Errorf("no callback in handle map: %d", handle))
	}

	result := make(chan C.UniffiForeignFutureStructI32, 1)
	cancel := make(chan struct{}, 1)
	guardHandle := cgo.NewHandle(cancel)
	*uniffiOutReturn = C.UniffiForeignFuture{
		handle: C.uint64_t(guardHandle),
		free:   C.UniffiForeignFutureFree(C.futures_uniffiFreeGorutine),
	}

	// Wait for compleation or cancel
	go func() {
		select {
		case <-cancel:
		case res := <-result:
			C.call_UniffiForeignFutureCompleteI32(uniffiFutureCallback, uniffiCallbackData, res)
		}
	}()

	// Eval callback asynchroniously
	go func() {
		asyncResult := &C.UniffiForeignFutureStructI32{}
		uniffiOutReturn := &asyncResult.returnValue
		callStatus := &asyncResult.callStatus
		defer func() {
			result <- *asyncResult
		}()

		res, err :=
			uniffiObj.TryFromString(
				FfiConverterInt32INSTANCE.Lift(delayMs),
				FfiConverterStringINSTANCE.Lift(GoRustBuffer{
					inner: value,
				}),
			)

		if err != nil {
			var actualError *ParserError
			if errors.As(err, &actualError) {
				*callStatus = C.RustCallStatus{
					code:     C.int8_t(uniffiCallbackResultError),
					errorBuf: FfiConverterParserErrorINSTANCE.Lower(actualError),
				}
			} else {
				*callStatus = C.RustCallStatus{
					code: C.int8_t(uniffiCallbackUnexpectedResultError),
				}
			}
			return
		}

		*uniffiOutReturn = FfiConverterInt32INSTANCE.Lower(res)
	}()
}

//export uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserMethod2
func uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserMethod2(uniffiHandle C.uint64_t, delayMs C.int32_t, uniffiFutureCallback C.UniffiForeignFutureCompleteVoid, uniffiCallbackData C.uint64_t, uniffiOutReturn *C.UniffiForeignFuture) {
	handle := uint64(uniffiHandle)
	uniffiObj, ok := FfiConverterAsyncParserINSTANCE.handleMap.tryGet(handle)
	if !ok {
		panic(fmt.Errorf("no callback in handle map: %d", handle))
	}

	result := make(chan C.UniffiForeignFutureStructVoid, 1)
	cancel := make(chan struct{}, 1)
	guardHandle := cgo.NewHandle(cancel)
	*uniffiOutReturn = C.UniffiForeignFuture{
		handle: C.uint64_t(guardHandle),
		free:   C.UniffiForeignFutureFree(C.futures_uniffiFreeGorutine),
	}

	// Wait for compleation or cancel
	go func() {
		select {
		case <-cancel:
		case res := <-result:
			C.call_UniffiForeignFutureCompleteVoid(uniffiFutureCallback, uniffiCallbackData, res)
		}
	}()

	// Eval callback asynchroniously
	go func() {
		asyncResult := &C.UniffiForeignFutureStructVoid{}
		defer func() {
			result <- *asyncResult
		}()

		uniffiObj.Delay(
			FfiConverterInt32INSTANCE.Lift(delayMs),
		)

	}()
}

//export uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserMethod3
func uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserMethod3(uniffiHandle C.uint64_t, delayMs C.RustBuffer, uniffiFutureCallback C.UniffiForeignFutureCompleteVoid, uniffiCallbackData C.uint64_t, uniffiOutReturn *C.UniffiForeignFuture) {
	handle := uint64(uniffiHandle)
	uniffiObj, ok := FfiConverterAsyncParserINSTANCE.handleMap.tryGet(handle)
	if !ok {
		panic(fmt.Errorf("no callback in handle map: %d", handle))
	}

	result := make(chan C.UniffiForeignFutureStructVoid, 1)
	cancel := make(chan struct{}, 1)
	guardHandle := cgo.NewHandle(cancel)
	*uniffiOutReturn = C.UniffiForeignFuture{
		handle: C.uint64_t(guardHandle),
		free:   C.UniffiForeignFutureFree(C.futures_uniffiFreeGorutine),
	}

	// Wait for compleation or cancel
	go func() {
		select {
		case <-cancel:
		case res := <-result:
			C.call_UniffiForeignFutureCompleteVoid(uniffiFutureCallback, uniffiCallbackData, res)
		}
	}()

	// Eval callback asynchroniously
	go func() {
		asyncResult := &C.UniffiForeignFutureStructVoid{}
		callStatus := &asyncResult.callStatus
		defer func() {
			result <- *asyncResult
		}()

		err :=
			uniffiObj.TryDelay(
				FfiConverterStringINSTANCE.Lift(GoRustBuffer{
					inner: delayMs,
				}),
			)

		if err != nil {
			var actualError *ParserError
			if errors.As(err, &actualError) {
				*callStatus = C.RustCallStatus{
					code:     C.int8_t(uniffiCallbackResultError),
					errorBuf: FfiConverterParserErrorINSTANCE.Lower(actualError),
				}
			} else {
				*callStatus = C.RustCallStatus{
					code: C.int8_t(uniffiCallbackUnexpectedResultError),
				}
			}
			return
		}

	}()
}

var UniffiVTableCallbackInterfaceAsyncParserINSTANCE = C.UniffiVTableCallbackInterfaceAsyncParser{
	asString:      (C.UniffiCallbackInterfaceAsyncParserMethod0)(C.uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserMethod0),
	tryFromString: (C.UniffiCallbackInterfaceAsyncParserMethod1)(C.uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserMethod1),
	delay:         (C.UniffiCallbackInterfaceAsyncParserMethod2)(C.uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserMethod2),
	tryDelay:      (C.UniffiCallbackInterfaceAsyncParserMethod3)(C.uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserMethod3),

	uniffiFree: (C.UniffiCallbackInterfaceFree)(C.uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserFree),
}

//export uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserFree
func uniffi_futures_cgo_dispatchCallbackInterfaceAsyncParserFree(handle C.uint64_t) {
	FfiConverterAsyncParserINSTANCE.handleMap.remove(uint64(handle))
}

func (c FfiConverterAsyncParser) register() {
	C.uniffi_uniffi_futures_fn_init_callback_vtable_asyncparser(&UniffiVTableCallbackInterfaceAsyncParserINSTANCE)
}

type FallibleMegaphoneInterface interface {
}
type FallibleMegaphone struct {
	ffiObject FfiObject
}

func NewFallibleMegaphone() (*FallibleMegaphone, error) {
	res, err := uniffiRustCallAsync[MyError](
		FfiConverterMyErrorINSTANCE,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) unsafe.Pointer {
			res := C.ffi_uniffi_futures_rust_future_complete_pointer(handle, status)
			return res
		},
		// liftFn
		func(ffi unsafe.Pointer) *FallibleMegaphone {
			return FfiConverterFallibleMegaphoneINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_constructor_falliblemegaphone_new(),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_pointer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_pointer(handle)
		},
	)

	return res, err
}

func (object *FallibleMegaphone) Destroy() {
	runtime.SetFinalizer(object, nil)
	object.ffiObject.destroy()
}

type FfiConverterFallibleMegaphone struct{}

var FfiConverterFallibleMegaphoneINSTANCE = FfiConverterFallibleMegaphone{}

func (c FfiConverterFallibleMegaphone) Lift(pointer unsafe.Pointer) *FallibleMegaphone {
	result := &FallibleMegaphone{
		newFfiObject(
			pointer,
			func(pointer unsafe.Pointer, status *C.RustCallStatus) unsafe.Pointer {
				return C.uniffi_uniffi_futures_fn_clone_falliblemegaphone(pointer, status)
			},
			func(pointer unsafe.Pointer, status *C.RustCallStatus) {
				C.uniffi_uniffi_futures_fn_free_falliblemegaphone(pointer, status)
			},
		),
	}
	runtime.SetFinalizer(result, (*FallibleMegaphone).Destroy)
	return result
}

func (c FfiConverterFallibleMegaphone) Read(reader io.Reader) *FallibleMegaphone {
	return c.Lift(unsafe.Pointer(uintptr(readUint64(reader))))
}

func (c FfiConverterFallibleMegaphone) Lower(value *FallibleMegaphone) unsafe.Pointer {
	// TODO: this is bad - all synchronization from ObjectRuntime.go is discarded here,
	// because the pointer will be decremented immediately after this function returns,
	// and someone will be left holding onto a non-locked pointer.
	pointer := value.ffiObject.incrementPointer("*FallibleMegaphone")
	defer value.ffiObject.decrementPointer()
	return pointer

}

func (c FfiConverterFallibleMegaphone) Write(writer io.Writer, value *FallibleMegaphone) {
	writeUint64(writer, uint64(uintptr(c.Lower(value))))
}

type FfiDestroyerFallibleMegaphone struct{}

func (_ FfiDestroyerFallibleMegaphone) Destroy(value *FallibleMegaphone) {
	value.Destroy()
}

// A megaphone. Be careful with the neighbours.
type MegaphoneInterface interface {
	// An async method that can throw.
	FallibleMe(doFail bool) (uint8, error)
	// An async method that yells something after a certain time.
	SayAfter(ms uint16, who string) string
	// An async method that yells something after a certain time.
	//
	// Uses tokio's timer functionality.
	SayAfterWithTokio(ms uint16, who string) string
	// A sync method that yells something immediately.
	SayNow(who string) string
	// An async method without any extra arguments.
	Silence() string
}

// A megaphone. Be careful with the neighbours.
type Megaphone struct {
	ffiObject FfiObject
}

func NewMegaphone() *Megaphone {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) unsafe.Pointer {
			res := C.ffi_uniffi_futures_rust_future_complete_pointer(handle, status)
			return res
		},
		// liftFn
		func(ffi unsafe.Pointer) *Megaphone {
			return FfiConverterMegaphoneINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_constructor_megaphone_new(),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_pointer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_pointer(handle)
		},
	)

	return res
}

func MegaphoneSecondary() *Megaphone {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) unsafe.Pointer {
			res := C.ffi_uniffi_futures_rust_future_complete_pointer(handle, status)
			return res
		},
		// liftFn
		func(ffi unsafe.Pointer) *Megaphone {
			return FfiConverterMegaphoneINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_constructor_megaphone_secondary(),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_pointer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_pointer(handle)
		},
	)

	return res
}

// An async method that can throw.
func (_self *Megaphone) FallibleMe(doFail bool) (uint8, error) {
	_pointer := _self.ffiObject.incrementPointer("*Megaphone")
	defer _self.ffiObject.decrementPointer()
	res, err := uniffiRustCallAsync[MyError](
		FfiConverterMyErrorINSTANCE,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) C.uint8_t {
			res := C.ffi_uniffi_futures_rust_future_complete_u8(handle, status)
			return res
		},
		// liftFn
		func(ffi C.uint8_t) uint8 {
			return FfiConverterUint8INSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_method_megaphone_fallible_me(
			_pointer, FfiConverterBoolINSTANCE.Lower(doFail)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_u8(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_u8(handle)
		},
	)

	return res, err
}

// An async method that yells something after a certain time.
func (_self *Megaphone) SayAfter(ms uint16, who string) string {
	_pointer := _self.ffiObject.incrementPointer("*Megaphone")
	defer _self.ffiObject.decrementPointer()
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) string {
			return FfiConverterStringINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_method_megaphone_say_after(
			_pointer, FfiConverterUint16INSTANCE.Lower(ms), FfiConverterStringINSTANCE.Lower(who)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}

// An async method that yells something after a certain time.
//
// Uses tokio's timer functionality.
func (_self *Megaphone) SayAfterWithTokio(ms uint16, who string) string {
	_pointer := _self.ffiObject.incrementPointer("*Megaphone")
	defer _self.ffiObject.decrementPointer()
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) string {
			return FfiConverterStringINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_method_megaphone_say_after_with_tokio(
			_pointer, FfiConverterUint16INSTANCE.Lower(ms), FfiConverterStringINSTANCE.Lower(who)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}

// A sync method that yells something immediately.
func (_self *Megaphone) SayNow(who string) string {
	_pointer := _self.ffiObject.incrementPointer("*Megaphone")
	defer _self.ffiObject.decrementPointer()
	return FfiConverterStringINSTANCE.Lift(rustCall(func(_uniffiStatus *C.RustCallStatus) RustBufferI {
		return GoRustBuffer{
			inner: C.uniffi_uniffi_futures_fn_method_megaphone_say_now(
				_pointer, FfiConverterStringINSTANCE.Lower(who), _uniffiStatus),
		}
	}))
}

// An async method without any extra arguments.
func (_self *Megaphone) Silence() string {
	_pointer := _self.ffiObject.incrementPointer("*Megaphone")
	defer _self.ffiObject.decrementPointer()
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) string {
			return FfiConverterStringINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_method_megaphone_silence(
			_pointer),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}
func (object *Megaphone) Destroy() {
	runtime.SetFinalizer(object, nil)
	object.ffiObject.destroy()
}

type FfiConverterMegaphone struct{}

var FfiConverterMegaphoneINSTANCE = FfiConverterMegaphone{}

func (c FfiConverterMegaphone) Lift(pointer unsafe.Pointer) *Megaphone {
	result := &Megaphone{
		newFfiObject(
			pointer,
			func(pointer unsafe.Pointer, status *C.RustCallStatus) unsafe.Pointer {
				return C.uniffi_uniffi_futures_fn_clone_megaphone(pointer, status)
			},
			func(pointer unsafe.Pointer, status *C.RustCallStatus) {
				C.uniffi_uniffi_futures_fn_free_megaphone(pointer, status)
			},
		),
	}
	runtime.SetFinalizer(result, (*Megaphone).Destroy)
	return result
}

func (c FfiConverterMegaphone) Read(reader io.Reader) *Megaphone {
	return c.Lift(unsafe.Pointer(uintptr(readUint64(reader))))
}

func (c FfiConverterMegaphone) Lower(value *Megaphone) unsafe.Pointer {
	// TODO: this is bad - all synchronization from ObjectRuntime.go is discarded here,
	// because the pointer will be decremented immediately after this function returns,
	// and someone will be left holding onto a non-locked pointer.
	pointer := value.ffiObject.incrementPointer("*Megaphone")
	defer value.ffiObject.decrementPointer()
	return pointer

}

func (c FfiConverterMegaphone) Write(writer io.Writer, value *Megaphone) {
	writeUint64(writer, uint64(uintptr(c.Lower(value))))
}

type FfiDestroyerMegaphone struct{}

func (_ FfiDestroyerMegaphone) Destroy(value *Megaphone) {
	value.Destroy()
}

type SayAfterTraitInterface interface {
	SayAfter(ms uint16, who string) string
}
type SayAfterTrait struct {
	ffiObject FfiObject
}

func (_self *SayAfterTrait) SayAfter(ms uint16, who string) string {
	_pointer := _self.ffiObject.incrementPointer("*SayAfterTrait")
	defer _self.ffiObject.decrementPointer()
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) string {
			return FfiConverterStringINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_method_sayaftertrait_say_after(
			_pointer, FfiConverterUint16INSTANCE.Lower(ms), FfiConverterStringINSTANCE.Lower(who)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}
func (object *SayAfterTrait) Destroy() {
	runtime.SetFinalizer(object, nil)
	object.ffiObject.destroy()
}

type FfiConverterSayAfterTrait struct{}

var FfiConverterSayAfterTraitINSTANCE = FfiConverterSayAfterTrait{}

func (c FfiConverterSayAfterTrait) Lift(pointer unsafe.Pointer) *SayAfterTrait {
	result := &SayAfterTrait{
		newFfiObject(
			pointer,
			func(pointer unsafe.Pointer, status *C.RustCallStatus) unsafe.Pointer {
				return C.uniffi_uniffi_futures_fn_clone_sayaftertrait(pointer, status)
			},
			func(pointer unsafe.Pointer, status *C.RustCallStatus) {
				C.uniffi_uniffi_futures_fn_free_sayaftertrait(pointer, status)
			},
		),
	}
	runtime.SetFinalizer(result, (*SayAfterTrait).Destroy)
	return result
}

func (c FfiConverterSayAfterTrait) Read(reader io.Reader) *SayAfterTrait {
	return c.Lift(unsafe.Pointer(uintptr(readUint64(reader))))
}

func (c FfiConverterSayAfterTrait) Lower(value *SayAfterTrait) unsafe.Pointer {
	// TODO: this is bad - all synchronization from ObjectRuntime.go is discarded here,
	// because the pointer will be decremented immediately after this function returns,
	// and someone will be left holding onto a non-locked pointer.
	pointer := value.ffiObject.incrementPointer("*SayAfterTrait")
	defer value.ffiObject.decrementPointer()
	return pointer

}

func (c FfiConverterSayAfterTrait) Write(writer io.Writer, value *SayAfterTrait) {
	writeUint64(writer, uint64(uintptr(c.Lower(value))))
}

type FfiDestroyerSayAfterTrait struct{}

func (_ FfiDestroyerSayAfterTrait) Destroy(value *SayAfterTrait) {
	value.Destroy()
}

type SayAfterUdlTraitInterface interface {
	SayAfter(ms uint16, who string) string
}
type SayAfterUdlTrait struct {
	ffiObject FfiObject
}

func (_self *SayAfterUdlTrait) SayAfter(ms uint16, who string) string {
	_pointer := _self.ffiObject.incrementPointer("*SayAfterUdlTrait")
	defer _self.ffiObject.decrementPointer()
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) string {
			return FfiConverterStringINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_method_sayafterudltrait_say_after(
			_pointer, FfiConverterUint16INSTANCE.Lower(ms), FfiConverterStringINSTANCE.Lower(who)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}
func (object *SayAfterUdlTrait) Destroy() {
	runtime.SetFinalizer(object, nil)
	object.ffiObject.destroy()
}

type FfiConverterSayAfterUdlTrait struct{}

var FfiConverterSayAfterUdlTraitINSTANCE = FfiConverterSayAfterUdlTrait{}

func (c FfiConverterSayAfterUdlTrait) Lift(pointer unsafe.Pointer) *SayAfterUdlTrait {
	result := &SayAfterUdlTrait{
		newFfiObject(
			pointer,
			func(pointer unsafe.Pointer, status *C.RustCallStatus) unsafe.Pointer {
				return C.uniffi_uniffi_futures_fn_clone_sayafterudltrait(pointer, status)
			},
			func(pointer unsafe.Pointer, status *C.RustCallStatus) {
				C.uniffi_uniffi_futures_fn_free_sayafterudltrait(pointer, status)
			},
		),
	}
	runtime.SetFinalizer(result, (*SayAfterUdlTrait).Destroy)
	return result
}

func (c FfiConverterSayAfterUdlTrait) Read(reader io.Reader) *SayAfterUdlTrait {
	return c.Lift(unsafe.Pointer(uintptr(readUint64(reader))))
}

func (c FfiConverterSayAfterUdlTrait) Lower(value *SayAfterUdlTrait) unsafe.Pointer {
	// TODO: this is bad - all synchronization from ObjectRuntime.go is discarded here,
	// because the pointer will be decremented immediately after this function returns,
	// and someone will be left holding onto a non-locked pointer.
	pointer := value.ffiObject.incrementPointer("*SayAfterUdlTrait")
	defer value.ffiObject.decrementPointer()
	return pointer

}

func (c FfiConverterSayAfterUdlTrait) Write(writer io.Writer, value *SayAfterUdlTrait) {
	writeUint64(writer, uint64(uintptr(c.Lower(value))))
}

type FfiDestroyerSayAfterUdlTrait struct{}

func (_ FfiDestroyerSayAfterUdlTrait) Destroy(value *SayAfterUdlTrait) {
	value.Destroy()
}

// Non-blocking timer future.
type TimerFutureInterface interface {
}

// Non-blocking timer future.
type TimerFuture struct {
	ffiObject FfiObject
}

func (object *TimerFuture) Destroy() {
	runtime.SetFinalizer(object, nil)
	object.ffiObject.destroy()
}

type FfiConverterTimerFuture struct{}

var FfiConverterTimerFutureINSTANCE = FfiConverterTimerFuture{}

func (c FfiConverterTimerFuture) Lift(pointer unsafe.Pointer) *TimerFuture {
	result := &TimerFuture{
		newFfiObject(
			pointer,
			func(pointer unsafe.Pointer, status *C.RustCallStatus) unsafe.Pointer {
				return C.uniffi_uniffi_futures_fn_clone_timerfuture(pointer, status)
			},
			func(pointer unsafe.Pointer, status *C.RustCallStatus) {
				C.uniffi_uniffi_futures_fn_free_timerfuture(pointer, status)
			},
		),
	}
	runtime.SetFinalizer(result, (*TimerFuture).Destroy)
	return result
}

func (c FfiConverterTimerFuture) Read(reader io.Reader) *TimerFuture {
	return c.Lift(unsafe.Pointer(uintptr(readUint64(reader))))
}

func (c FfiConverterTimerFuture) Lower(value *TimerFuture) unsafe.Pointer {
	// TODO: this is bad - all synchronization from ObjectRuntime.go is discarded here,
	// because the pointer will be decremented immediately after this function returns,
	// and someone will be left holding onto a non-locked pointer.
	pointer := value.ffiObject.incrementPointer("*TimerFuture")
	defer value.ffiObject.decrementPointer()
	return pointer

}

func (c FfiConverterTimerFuture) Write(writer io.Writer, value *TimerFuture) {
	writeUint64(writer, uint64(uintptr(c.Lower(value))))
}

type FfiDestroyerTimerFuture struct{}

func (_ FfiDestroyerTimerFuture) Destroy(value *TimerFuture) {
	value.Destroy()
}

type UdlMegaphoneInterface interface {
	SayAfter(ms uint16, who string) string
}
type UdlMegaphone struct {
	ffiObject FfiObject
}

func NewUdlMegaphone() *UdlMegaphone {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) unsafe.Pointer {
			res := C.ffi_uniffi_futures_rust_future_complete_pointer(handle, status)
			return res
		},
		// liftFn
		func(ffi unsafe.Pointer) *UdlMegaphone {
			return FfiConverterUdlMegaphoneINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_constructor_udlmegaphone_new(),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_pointer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_pointer(handle)
		},
	)

	return res
}

func UdlMegaphoneSecondary() *UdlMegaphone {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) unsafe.Pointer {
			res := C.ffi_uniffi_futures_rust_future_complete_pointer(handle, status)
			return res
		},
		// liftFn
		func(ffi unsafe.Pointer) *UdlMegaphone {
			return FfiConverterUdlMegaphoneINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_constructor_udlmegaphone_secondary(),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_pointer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_pointer(handle)
		},
	)

	return res
}

func (_self *UdlMegaphone) SayAfter(ms uint16, who string) string {
	_pointer := _self.ffiObject.incrementPointer("*UdlMegaphone")
	defer _self.ffiObject.decrementPointer()
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) string {
			return FfiConverterStringINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_method_udlmegaphone_say_after(
			_pointer, FfiConverterUint16INSTANCE.Lower(ms), FfiConverterStringINSTANCE.Lower(who)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}
func (object *UdlMegaphone) Destroy() {
	runtime.SetFinalizer(object, nil)
	object.ffiObject.destroy()
}

type FfiConverterUdlMegaphone struct{}

var FfiConverterUdlMegaphoneINSTANCE = FfiConverterUdlMegaphone{}

func (c FfiConverterUdlMegaphone) Lift(pointer unsafe.Pointer) *UdlMegaphone {
	result := &UdlMegaphone{
		newFfiObject(
			pointer,
			func(pointer unsafe.Pointer, status *C.RustCallStatus) unsafe.Pointer {
				return C.uniffi_uniffi_futures_fn_clone_udlmegaphone(pointer, status)
			},
			func(pointer unsafe.Pointer, status *C.RustCallStatus) {
				C.uniffi_uniffi_futures_fn_free_udlmegaphone(pointer, status)
			},
		),
	}
	runtime.SetFinalizer(result, (*UdlMegaphone).Destroy)
	return result
}

func (c FfiConverterUdlMegaphone) Read(reader io.Reader) *UdlMegaphone {
	return c.Lift(unsafe.Pointer(uintptr(readUint64(reader))))
}

func (c FfiConverterUdlMegaphone) Lower(value *UdlMegaphone) unsafe.Pointer {
	// TODO: this is bad - all synchronization from ObjectRuntime.go is discarded here,
	// because the pointer will be decremented immediately after this function returns,
	// and someone will be left holding onto a non-locked pointer.
	pointer := value.ffiObject.incrementPointer("*UdlMegaphone")
	defer value.ffiObject.decrementPointer()
	return pointer

}

func (c FfiConverterUdlMegaphone) Write(writer io.Writer, value *UdlMegaphone) {
	writeUint64(writer, uint64(uintptr(c.Lower(value))))
}

type FfiDestroyerUdlMegaphone struct{}

func (_ FfiDestroyerUdlMegaphone) Destroy(value *UdlMegaphone) {
	value.Destroy()
}

type MyRecord struct {
	A string
	B uint32
}

func (r *MyRecord) Destroy() {
	FfiDestroyerString{}.Destroy(r.A)
	FfiDestroyerUint32{}.Destroy(r.B)
}

type FfiConverterMyRecord struct{}

var FfiConverterMyRecordINSTANCE = FfiConverterMyRecord{}

func (c FfiConverterMyRecord) Lift(rb RustBufferI) MyRecord {
	return LiftFromRustBuffer[MyRecord](c, rb)
}

func (c FfiConverterMyRecord) Read(reader io.Reader) MyRecord {
	return MyRecord{
		FfiConverterStringINSTANCE.Read(reader),
		FfiConverterUint32INSTANCE.Read(reader),
	}
}

func (c FfiConverterMyRecord) Lower(value MyRecord) C.RustBuffer {
	return LowerIntoRustBuffer[MyRecord](c, value)
}

func (c FfiConverterMyRecord) Write(writer io.Writer, value MyRecord) {
	FfiConverterStringINSTANCE.Write(writer, value.A)
	FfiConverterUint32INSTANCE.Write(writer, value.B)
}

type FfiDestroyerMyRecord struct{}

func (_ FfiDestroyerMyRecord) Destroy(value MyRecord) {
	value.Destroy()
}

type SharedResourceOptions struct {
	ReleaseAfterMs uint16
	TimeoutMs      uint16
}

func (r *SharedResourceOptions) Destroy() {
	FfiDestroyerUint16{}.Destroy(r.ReleaseAfterMs)
	FfiDestroyerUint16{}.Destroy(r.TimeoutMs)
}

type FfiConverterSharedResourceOptions struct{}

var FfiConverterSharedResourceOptionsINSTANCE = FfiConverterSharedResourceOptions{}

func (c FfiConverterSharedResourceOptions) Lift(rb RustBufferI) SharedResourceOptions {
	return LiftFromRustBuffer[SharedResourceOptions](c, rb)
}

func (c FfiConverterSharedResourceOptions) Read(reader io.Reader) SharedResourceOptions {
	return SharedResourceOptions{
		FfiConverterUint16INSTANCE.Read(reader),
		FfiConverterUint16INSTANCE.Read(reader),
	}
}

func (c FfiConverterSharedResourceOptions) Lower(value SharedResourceOptions) C.RustBuffer {
	return LowerIntoRustBuffer[SharedResourceOptions](c, value)
}

func (c FfiConverterSharedResourceOptions) Write(writer io.Writer, value SharedResourceOptions) {
	FfiConverterUint16INSTANCE.Write(writer, value.ReleaseAfterMs)
	FfiConverterUint16INSTANCE.Write(writer, value.TimeoutMs)
}

type FfiDestroyerSharedResourceOptions struct{}

func (_ FfiDestroyerSharedResourceOptions) Destroy(value SharedResourceOptions) {
	value.Destroy()
}

type AsyncError struct {
	err error
}

// Convience method to turn *AsyncError into error
// Avoiding treating nil pointer as non nil error interface
func (err *AsyncError) AsError() error {
	if err == nil {
		return nil
	} else {
		return err
	}
}

func (err AsyncError) Error() string {
	return fmt.Sprintf("AsyncError: %s", err.err.Error())
}

func (err AsyncError) Unwrap() error {
	return err.err
}

// Err* are used for checking error type with `errors.Is`
var ErrAsyncErrorTimeout = fmt.Errorf("AsyncErrorTimeout")

// Variant structs
type AsyncErrorTimeout struct {
}

func NewAsyncErrorTimeout() *AsyncError {
	return &AsyncError{err: &AsyncErrorTimeout{}}
}

func (e AsyncErrorTimeout) destroy() {
}

func (err AsyncErrorTimeout) Error() string {
	return fmt.Sprint("Timeout")
}

func (self AsyncErrorTimeout) Is(target error) bool {
	return target == ErrAsyncErrorTimeout
}

type FfiConverterAsyncError struct{}

var FfiConverterAsyncErrorINSTANCE = FfiConverterAsyncError{}

func (c FfiConverterAsyncError) Lift(eb RustBufferI) *AsyncError {
	return LiftFromRustBuffer[*AsyncError](c, eb)
}

func (c FfiConverterAsyncError) Lower(value *AsyncError) C.RustBuffer {
	return LowerIntoRustBuffer[*AsyncError](c, value)
}

func (c FfiConverterAsyncError) Read(reader io.Reader) *AsyncError {
	errorID := readUint32(reader)

	switch errorID {
	case 1:
		return &AsyncError{&AsyncErrorTimeout{}}
	default:
		panic(fmt.Sprintf("Unknown error code %d in FfiConverterAsyncError.Read()", errorID))
	}
}

func (c FfiConverterAsyncError) Write(writer io.Writer, value *AsyncError) {
	switch variantValue := value.err.(type) {
	case *AsyncErrorTimeout:
		writeInt32(writer, 1)
	default:
		_ = variantValue
		panic(fmt.Sprintf("invalid error value `%v` in FfiConverterAsyncError.Write", value))
	}
}

type FfiDestroyerAsyncError struct{}

func (_ FfiDestroyerAsyncError) Destroy(value *AsyncError) {
	switch variantValue := value.err.(type) {
	case AsyncErrorTimeout:
		variantValue.destroy()
	default:
		_ = variantValue
		panic(fmt.Sprintf("invalid error value `%v` in FfiDestroyerAsyncError.Destroy", value))
	}
}

type MyError struct {
	err error
}

// Convience method to turn *MyError into error
// Avoiding treating nil pointer as non nil error interface
func (err *MyError) AsError() error {
	if err == nil {
		return nil
	} else {
		return err
	}
}

func (err MyError) Error() string {
	return fmt.Sprintf("MyError: %s", err.err.Error())
}

func (err MyError) Unwrap() error {
	return err.err
}

// Err* are used for checking error type with `errors.Is`
var ErrMyErrorFoo = fmt.Errorf("MyErrorFoo")

// Variant structs
type MyErrorFoo struct {
}

func NewMyErrorFoo() *MyError {
	return &MyError{err: &MyErrorFoo{}}
}

func (e MyErrorFoo) destroy() {
}

func (err MyErrorFoo) Error() string {
	return fmt.Sprint("Foo")
}

func (self MyErrorFoo) Is(target error) bool {
	return target == ErrMyErrorFoo
}

type FfiConverterMyError struct{}

var FfiConverterMyErrorINSTANCE = FfiConverterMyError{}

func (c FfiConverterMyError) Lift(eb RustBufferI) *MyError {
	return LiftFromRustBuffer[*MyError](c, eb)
}

func (c FfiConverterMyError) Lower(value *MyError) C.RustBuffer {
	return LowerIntoRustBuffer[*MyError](c, value)
}

func (c FfiConverterMyError) Read(reader io.Reader) *MyError {
	errorID := readUint32(reader)

	switch errorID {
	case 1:
		return &MyError{&MyErrorFoo{}}
	default:
		panic(fmt.Sprintf("Unknown error code %d in FfiConverterMyError.Read()", errorID))
	}
}

func (c FfiConverterMyError) Write(writer io.Writer, value *MyError) {
	switch variantValue := value.err.(type) {
	case *MyErrorFoo:
		writeInt32(writer, 1)
	default:
		_ = variantValue
		panic(fmt.Sprintf("invalid error value `%v` in FfiConverterMyError.Write", value))
	}
}

type FfiDestroyerMyError struct{}

func (_ FfiDestroyerMyError) Destroy(value *MyError) {
	switch variantValue := value.err.(type) {
	case MyErrorFoo:
		variantValue.destroy()
	default:
		_ = variantValue
		panic(fmt.Sprintf("invalid error value `%v` in FfiDestroyerMyError.Destroy", value))
	}
}

type ParserError struct {
	err error
}

// Convience method to turn *ParserError into error
// Avoiding treating nil pointer as non nil error interface
func (err *ParserError) AsError() error {
	if err == nil {
		return nil
	} else {
		return err
	}
}

func (err ParserError) Error() string {
	return fmt.Sprintf("ParserError: %s", err.err.Error())
}

func (err ParserError) Unwrap() error {
	return err.err
}

// Err* are used for checking error type with `errors.Is`
var ErrParserErrorNotAnInt = fmt.Errorf("ParserErrorNotAnInt")
var ErrParserErrorUnexpectedError = fmt.Errorf("ParserErrorUnexpectedError")

// Variant structs
type ParserErrorNotAnInt struct {
}

func NewParserErrorNotAnInt() *ParserError {
	return &ParserError{err: &ParserErrorNotAnInt{}}
}

func (e ParserErrorNotAnInt) destroy() {
}

func (err ParserErrorNotAnInt) Error() string {
	return fmt.Sprint("NotAnInt")
}

func (self ParserErrorNotAnInt) Is(target error) bool {
	return target == ErrParserErrorNotAnInt
}

type ParserErrorUnexpectedError struct {
}

func NewParserErrorUnexpectedError() *ParserError {
	return &ParserError{err: &ParserErrorUnexpectedError{}}
}

func (e ParserErrorUnexpectedError) destroy() {
}

func (err ParserErrorUnexpectedError) Error() string {
	return fmt.Sprint("UnexpectedError")
}

func (self ParserErrorUnexpectedError) Is(target error) bool {
	return target == ErrParserErrorUnexpectedError
}

type FfiConverterParserError struct{}

var FfiConverterParserErrorINSTANCE = FfiConverterParserError{}

func (c FfiConverterParserError) Lift(eb RustBufferI) *ParserError {
	return LiftFromRustBuffer[*ParserError](c, eb)
}

func (c FfiConverterParserError) Lower(value *ParserError) C.RustBuffer {
	return LowerIntoRustBuffer[*ParserError](c, value)
}

func (c FfiConverterParserError) Read(reader io.Reader) *ParserError {
	errorID := readUint32(reader)

	switch errorID {
	case 1:
		return &ParserError{&ParserErrorNotAnInt{}}
	case 2:
		return &ParserError{&ParserErrorUnexpectedError{}}
	default:
		panic(fmt.Sprintf("Unknown error code %d in FfiConverterParserError.Read()", errorID))
	}
}

func (c FfiConverterParserError) Write(writer io.Writer, value *ParserError) {
	switch variantValue := value.err.(type) {
	case *ParserErrorNotAnInt:
		writeInt32(writer, 1)
	case *ParserErrorUnexpectedError:
		writeInt32(writer, 2)
	default:
		_ = variantValue
		panic(fmt.Sprintf("invalid error value `%v` in FfiConverterParserError.Write", value))
	}
}

type FfiDestroyerParserError struct{}

func (_ FfiDestroyerParserError) Destroy(value *ParserError) {
	switch variantValue := value.err.(type) {
	case ParserErrorNotAnInt:
		variantValue.destroy()
	case ParserErrorUnexpectedError:
		variantValue.destroy()
	default:
		_ = variantValue
		panic(fmt.Sprintf("invalid error value `%v` in FfiDestroyerParserError.Destroy", value))
	}
}

type FfiConverterOptionalMegaphone struct{}

var FfiConverterOptionalMegaphoneINSTANCE = FfiConverterOptionalMegaphone{}

func (c FfiConverterOptionalMegaphone) Lift(rb RustBufferI) **Megaphone {
	return LiftFromRustBuffer[**Megaphone](c, rb)
}

func (_ FfiConverterOptionalMegaphone) Read(reader io.Reader) **Megaphone {
	if readInt8(reader) == 0 {
		return nil
	}
	temp := FfiConverterMegaphoneINSTANCE.Read(reader)
	return &temp
}

func (c FfiConverterOptionalMegaphone) Lower(value **Megaphone) C.RustBuffer {
	return LowerIntoRustBuffer[**Megaphone](c, value)
}

func (_ FfiConverterOptionalMegaphone) Write(writer io.Writer, value **Megaphone) {
	if value == nil {
		writeInt8(writer, 0)
	} else {
		writeInt8(writer, 1)
		FfiConverterMegaphoneINSTANCE.Write(writer, *value)
	}
}

type FfiDestroyerOptionalMegaphone struct{}

func (_ FfiDestroyerOptionalMegaphone) Destroy(value **Megaphone) {
	if value != nil {
		FfiDestroyerMegaphone{}.Destroy(*value)
	}
}

type FfiConverterSequenceSayAfterTrait struct{}

var FfiConverterSequenceSayAfterTraitINSTANCE = FfiConverterSequenceSayAfterTrait{}

func (c FfiConverterSequenceSayAfterTrait) Lift(rb RustBufferI) []*SayAfterTrait {
	return LiftFromRustBuffer[[]*SayAfterTrait](c, rb)
}

func (c FfiConverterSequenceSayAfterTrait) Read(reader io.Reader) []*SayAfterTrait {
	length := readInt32(reader)
	if length == 0 {
		return nil
	}
	result := make([]*SayAfterTrait, 0, length)
	for i := int32(0); i < length; i++ {
		result = append(result, FfiConverterSayAfterTraitINSTANCE.Read(reader))
	}
	return result
}

func (c FfiConverterSequenceSayAfterTrait) Lower(value []*SayAfterTrait) C.RustBuffer {
	return LowerIntoRustBuffer[[]*SayAfterTrait](c, value)
}

func (c FfiConverterSequenceSayAfterTrait) Write(writer io.Writer, value []*SayAfterTrait) {
	if len(value) > math.MaxInt32 {
		panic("[]*SayAfterTrait is too large to fit into Int32")
	}

	writeInt32(writer, int32(len(value)))
	for _, item := range value {
		FfiConverterSayAfterTraitINSTANCE.Write(writer, item)
	}
}

type FfiDestroyerSequenceSayAfterTrait struct{}

func (FfiDestroyerSequenceSayAfterTrait) Destroy(sequence []*SayAfterTrait) {
	for _, value := range sequence {
		FfiDestroyerSayAfterTrait{}.Destroy(value)
	}
}

type FfiConverterSequenceSayAfterUdlTrait struct{}

var FfiConverterSequenceSayAfterUdlTraitINSTANCE = FfiConverterSequenceSayAfterUdlTrait{}

func (c FfiConverterSequenceSayAfterUdlTrait) Lift(rb RustBufferI) []*SayAfterUdlTrait {
	return LiftFromRustBuffer[[]*SayAfterUdlTrait](c, rb)
}

func (c FfiConverterSequenceSayAfterUdlTrait) Read(reader io.Reader) []*SayAfterUdlTrait {
	length := readInt32(reader)
	if length == 0 {
		return nil
	}
	result := make([]*SayAfterUdlTrait, 0, length)
	for i := int32(0); i < length; i++ {
		result = append(result, FfiConverterSayAfterUdlTraitINSTANCE.Read(reader))
	}
	return result
}

func (c FfiConverterSequenceSayAfterUdlTrait) Lower(value []*SayAfterUdlTrait) C.RustBuffer {
	return LowerIntoRustBuffer[[]*SayAfterUdlTrait](c, value)
}

func (c FfiConverterSequenceSayAfterUdlTrait) Write(writer io.Writer, value []*SayAfterUdlTrait) {
	if len(value) > math.MaxInt32 {
		panic("[]*SayAfterUdlTrait is too large to fit into Int32")
	}

	writeInt32(writer, int32(len(value)))
	for _, item := range value {
		FfiConverterSayAfterUdlTraitINSTANCE.Write(writer, item)
	}
}

type FfiDestroyerSequenceSayAfterUdlTrait struct{}

func (FfiDestroyerSequenceSayAfterUdlTrait) Destroy(sequence []*SayAfterUdlTrait) {
	for _, value := range sequence {
		FfiDestroyerSayAfterUdlTrait{}.Destroy(value)
	}
}

const (
	uniffiRustFuturePollReady      int8 = 0
	uniffiRustFuturePollMaybeReady int8 = 1
)

type rustFuturePollFunc func(C.uint64_t, C.UniffiRustFutureContinuationCallback, C.uint64_t)
type rustFutureCompleteFunc[T any] func(C.uint64_t, *C.RustCallStatus) T
type rustFutureFreeFunc func(C.uint64_t)

//export futures_uniffiFutureContinuationCallback
func futures_uniffiFutureContinuationCallback(data C.uint64_t, pollResult C.int8_t) {
	h := cgo.Handle(uintptr(data))
	waiter := h.Value().(chan int8)
	waiter <- int8(pollResult)
}

func uniffiRustCallAsync[E any, T any, F any](
	errConverter BufReader[*E],
	completeFunc rustFutureCompleteFunc[F],
	liftFunc func(F) T,
	rustFuture C.uint64_t,
	pollFunc rustFuturePollFunc,
	freeFunc rustFutureFreeFunc,
) (T, *E) {
	defer freeFunc(rustFuture)

	pollResult := int8(-1)
	waiter := make(chan int8, 1)

	chanHandle := cgo.NewHandle(waiter)
	defer chanHandle.Delete()

	for pollResult != uniffiRustFuturePollReady {
		pollFunc(
			rustFuture,
			(C.UniffiRustFutureContinuationCallback)(C.futures_uniffiFutureContinuationCallback),
			C.uint64_t(chanHandle),
		)
		pollResult = <-waiter
	}

	var goValue T
	var ffiValue F
	var err *E

	ffiValue, err = rustCallWithError(errConverter, func(status *C.RustCallStatus) F {
		return completeFunc(rustFuture, status)
	})
	if err != nil {
		return goValue, err
	}
	return liftFunc(ffiValue), nil
}

//export futures_uniffiFreeGorutine
func futures_uniffiFreeGorutine(data C.uint64_t) {
	handle := cgo.Handle(uintptr(data))
	defer handle.Delete()

	guard := handle.Value().(chan struct{})
	guard <- struct{}{}
}

func AlwaysReady() bool {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) C.int8_t {
			res := C.ffi_uniffi_futures_rust_future_complete_i8(handle, status)
			return res
		},
		// liftFn
		func(ffi C.int8_t) bool {
			return FfiConverterBoolINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_always_ready(),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_i8(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_i8(handle)
		},
	)

	return res
}

func AsStringUsingTrait(obj AsyncParser, delayMs int32, value int32) string {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) string {
			return FfiConverterStringINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_as_string_using_trait(FfiConverterAsyncParserINSTANCE.Lower(obj), FfiConverterInt32INSTANCE.Lower(delayMs), FfiConverterInt32INSTANCE.Lower(value)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}

// Async function that possibly generates a new `Megaphone`.
func AsyncMaybeNewMegaphone(y bool) **Megaphone {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) **Megaphone {
			return FfiConverterOptionalMegaphoneINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_async_maybe_new_megaphone(FfiConverterBoolINSTANCE.Lower(y)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}

// Async function that generates a new `Megaphone`.
func AsyncNewMegaphone() *Megaphone {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) unsafe.Pointer {
			res := C.ffi_uniffi_futures_rust_future_complete_pointer(handle, status)
			return res
		},
		// liftFn
		func(ffi unsafe.Pointer) *Megaphone {
			return FfiConverterMegaphoneINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_async_new_megaphone(),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_pointer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_pointer(handle)
		},
	)

	return res
}

// Async function that sleeps!
func BrokenSleep(ms uint16, failAfter uint16) {
	uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) struct{} {
			C.ffi_uniffi_futures_rust_future_complete_void(handle, status)
			return struct{}{}
		},
		// liftFn
		func(_ struct{}) struct{} { return struct{}{} },
		C.uniffi_uniffi_futures_fn_func_broken_sleep(FfiConverterUint16INSTANCE.Lower(ms), FfiConverterUint16INSTANCE.Lower(failAfter)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_void(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_void(handle)
		},
	)

}

func CancelDelayUsingTrait(obj AsyncParser, delayMs int32) {
	uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) struct{} {
			C.ffi_uniffi_futures_rust_future_complete_void(handle, status)
			return struct{}{}
		},
		// liftFn
		func(_ struct{}) struct{} { return struct{}{} },
		C.uniffi_uniffi_futures_fn_func_cancel_delay_using_trait(FfiConverterAsyncParserINSTANCE.Lower(obj), FfiConverterInt32INSTANCE.Lower(delayMs)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_void(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_void(handle)
		},
	)

}

func CreateTimerFuture(ms uint16) *TimerFuture {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) unsafe.Pointer {
			res := C.ffi_uniffi_futures_rust_future_complete_pointer(handle, status)
			return res
		},
		// liftFn
		func(ffi unsafe.Pointer) *TimerFuture {
			return FfiConverterTimerFutureINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_create_timer_future(FfiConverterUint16INSTANCE.Lower(ms)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_pointer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_pointer(handle)
		},
	)

	return res
}

func DelayUsingTrait(obj AsyncParser, delayMs int32) {
	uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) struct{} {
			C.ffi_uniffi_futures_rust_future_complete_void(handle, status)
			return struct{}{}
		},
		// liftFn
		func(_ struct{}) struct{} { return struct{}{} },
		C.uniffi_uniffi_futures_fn_func_delay_using_trait(FfiConverterAsyncParserINSTANCE.Lower(obj), FfiConverterInt32INSTANCE.Lower(delayMs)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_void(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_void(handle)
		},
	)

}

func FallibleMe(doFail bool) (uint8, error) {
	res, err := uniffiRustCallAsync[MyError](
		FfiConverterMyErrorINSTANCE,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) C.uint8_t {
			res := C.ffi_uniffi_futures_rust_future_complete_u8(handle, status)
			return res
		},
		// liftFn
		func(ffi C.uint8_t) uint8 {
			return FfiConverterUint8INSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_fallible_me(FfiConverterBoolINSTANCE.Lower(doFail)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_u8(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_u8(handle)
		},
	)

	return res, err
}

func FallibleStruct(doFail bool) (*Megaphone, error) {
	res, err := uniffiRustCallAsync[MyError](
		FfiConverterMyErrorINSTANCE,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) unsafe.Pointer {
			res := C.ffi_uniffi_futures_rust_future_complete_pointer(handle, status)
			return res
		},
		// liftFn
		func(ffi unsafe.Pointer) *Megaphone {
			return FfiConverterMegaphoneINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_fallible_struct(FfiConverterBoolINSTANCE.Lower(doFail)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_pointer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_pointer(handle)
		},
	)

	return res, err
}

func GetSayAfterTraits() []*SayAfterTrait {
	return FfiConverterSequenceSayAfterTraitINSTANCE.Lift(rustCall(func(_uniffiStatus *C.RustCallStatus) RustBufferI {
		return GoRustBuffer{
			inner: C.uniffi_uniffi_futures_fn_func_get_say_after_traits(_uniffiStatus),
		}
	}))
}

func GetSayAfterUdlTraits() []*SayAfterUdlTrait {
	return FfiConverterSequenceSayAfterUdlTraitINSTANCE.Lift(rustCall(func(_uniffiStatus *C.RustCallStatus) RustBufferI {
		return GoRustBuffer{
			inner: C.uniffi_uniffi_futures_fn_func_get_say_after_udl_traits(_uniffiStatus),
		}
	}))
}

// Sync function.
func Greet(who string) string {
	return FfiConverterStringINSTANCE.Lift(rustCall(func(_uniffiStatus *C.RustCallStatus) RustBufferI {
		return GoRustBuffer{
			inner: C.uniffi_uniffi_futures_fn_func_greet(FfiConverterStringINSTANCE.Lower(who), _uniffiStatus),
		}
	}))
}

// Sync function that generates a new `Megaphone`.
//
// It builds a `Megaphone` which has async methods on it.
func NewMegaphoneSync() *Megaphone {
	return FfiConverterMegaphoneINSTANCE.Lift(rustCall(func(_uniffiStatus *C.RustCallStatus) unsafe.Pointer {
		return C.uniffi_uniffi_futures_fn_func_new_megaphone_sync(_uniffiStatus)
	}))
}

func NewMyRecord(a string, b uint32) MyRecord {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) MyRecord {
			return FfiConverterMyRecordINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_new_my_record(FfiConverterStringINSTANCE.Lower(a), FfiConverterUint32INSTANCE.Lower(b)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}

// Async function that says something after 2s.
func Say() string {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) string {
			return FfiConverterStringINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_say(),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}

// Async function that says something after a certain time.
func SayAfter(ms uint16, who string) string {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) string {
			return FfiConverterStringINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_say_after(FfiConverterUint16INSTANCE.Lower(ms), FfiConverterStringINSTANCE.Lower(who)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}

// Async function that inputs `Megaphone`.
func SayAfterWithMegaphone(megaphone *Megaphone, ms uint16, who string) string {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) string {
			return FfiConverterStringINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_say_after_with_megaphone(FfiConverterMegaphoneINSTANCE.Lower(megaphone), FfiConverterUint16INSTANCE.Lower(ms), FfiConverterStringINSTANCE.Lower(who)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}

func SayAfterWithTokio(ms uint16, who string) string {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) RustBufferI {
			res := C.ffi_uniffi_futures_rust_future_complete_rust_buffer(handle, status)
			return GoRustBuffer{
				inner: res,
			}
		},
		// liftFn
		func(ffi RustBufferI) string {
			return FfiConverterStringINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_say_after_with_tokio(FfiConverterUint16INSTANCE.Lower(ms), FfiConverterStringINSTANCE.Lower(who)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_rust_buffer(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_rust_buffer(handle)
		},
	)

	return res
}

// Async function that sleeps!
func Sleep(ms uint16) bool {
	res, _ := uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) C.int8_t {
			res := C.ffi_uniffi_futures_rust_future_complete_i8(handle, status)
			return res
		},
		// liftFn
		func(ffi C.int8_t) bool {
			return FfiConverterBoolINSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_sleep(FfiConverterUint16INSTANCE.Lower(ms)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_i8(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_i8(handle)
		},
	)

	return res
}

// Async function that sleeps with no return type
func SleepNoReturn(ms uint16) {
	uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) struct{} {
			C.ffi_uniffi_futures_rust_future_complete_void(handle, status)
			return struct{}{}
		},
		// liftFn
		func(_ struct{}) struct{} { return struct{}{} },
		C.uniffi_uniffi_futures_fn_func_sleep_no_return(FfiConverterUint16INSTANCE.Lower(ms)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_void(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_void(handle)
		},
	)

}

func TryDelayUsingTrait(obj AsyncParser, delayMs string) error {
	_, err := uniffiRustCallAsync[ParserError](
		FfiConverterParserErrorINSTANCE,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) struct{} {
			C.ffi_uniffi_futures_rust_future_complete_void(handle, status)
			return struct{}{}
		},
		// liftFn
		func(_ struct{}) struct{} { return struct{}{} },
		C.uniffi_uniffi_futures_fn_func_try_delay_using_trait(FfiConverterAsyncParserINSTANCE.Lower(obj), FfiConverterStringINSTANCE.Lower(delayMs)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_void(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_void(handle)
		},
	)

	return err
}

func TryFromStringUsingTrait(obj AsyncParser, delayMs int32, value string) (int32, error) {
	res, err := uniffiRustCallAsync[ParserError](
		FfiConverterParserErrorINSTANCE,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) C.int32_t {
			res := C.ffi_uniffi_futures_rust_future_complete_i32(handle, status)
			return res
		},
		// liftFn
		func(ffi C.int32_t) int32 {
			return FfiConverterInt32INSTANCE.Lift(ffi)
		},
		C.uniffi_uniffi_futures_fn_func_try_from_string_using_trait(FfiConverterAsyncParserINSTANCE.Lower(obj), FfiConverterInt32INSTANCE.Lower(delayMs), FfiConverterStringINSTANCE.Lower(value)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_i32(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_i32(handle)
		},
	)

	return res, err
}

func UseSharedResource(options SharedResourceOptions) error {
	_, err := uniffiRustCallAsync[AsyncError](
		FfiConverterAsyncErrorINSTANCE,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) struct{} {
			C.ffi_uniffi_futures_rust_future_complete_void(handle, status)
			return struct{}{}
		},
		// liftFn
		func(_ struct{}) struct{} { return struct{}{} },
		C.uniffi_uniffi_futures_fn_func_use_shared_resource(FfiConverterSharedResourceOptionsINSTANCE.Lower(options)),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_void(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_void(handle)
		},
	)

	return err
}

func Void() {
	uniffiRustCallAsync[error](
		nil,
		// completeFn
		func(handle C.uint64_t, status *C.RustCallStatus) struct{} {
			C.ffi_uniffi_futures_rust_future_complete_void(handle, status)
			return struct{}{}
		},
		// liftFn
		func(_ struct{}) struct{} { return struct{}{} },
		C.uniffi_uniffi_futures_fn_func_void(),
		// pollFn
		func(handle C.uint64_t, continuation C.UniffiRustFutureContinuationCallback, data C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_poll_void(handle, continuation, data)
		},
		// freeFn
		func(handle C.uint64_t) {
			C.ffi_uniffi_futures_rust_future_free_void(handle)
		},
	)

}
