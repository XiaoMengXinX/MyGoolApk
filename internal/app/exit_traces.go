package app

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
)

// tombstoneText describes the crashing thread of a native crash's trace, a
// Tombstone message of Android's debuggerd/proto/tombstone.proto: its
// signal, abort message and backtrace. The registers, memory and log
// lines the trace also holds are left out.
func tombstoneText(trace []byte) string {
	var out strings.Builder
	var crashed uint64
	var threads [][]byte
	protoFields(trace, func(field int, value uint64, data []byte) {
		switch field {
		case 2:
			fmt.Fprintf(&out, "build: %s\n", data)
		case 6:
			crashed = value
		case 10:
			out.WriteString(signalText(data))
		case 14:
			fmt.Fprintf(&out, "abort message: %s\n", data)
		case 15:
			protoFields(data, func(field int, _ uint64, data []byte) {
				if field == 1 {
					fmt.Fprintf(&out, "cause: %s\n", data)
				}
			})
		case 16:
			threads = append(threads, data)
		}
	})
	for _, entry := range threads {
		var id uint64
		var thread []byte
		protoFields(entry, func(field int, value uint64, data []byte) {
			switch field {
			case 1:
				id = value
			case 2:
				thread = data
			}
		})
		if id == crashed {
			out.WriteString(threadText(thread))
		}
	}
	return out.String()
}

func signalText(signal []byte) string {
	var number, code, address uint64
	var name, codeName []byte
	protoFields(signal, func(field int, value uint64, data []byte) {
		switch field {
		case 1:
			number = value
		case 2:
			name = data
		case 3:
			code = value
		case 4:
			codeName = data
		case 9:
			address = value
		}
	})
	return fmt.Sprintf("signal %d (%s), code %d (%s), fault addr 0x%x\n", number, name, int32(code), codeName, address)
}

func threadText(thread []byte) string {
	var out strings.Builder
	frames := 0
	protoFields(thread, func(field int, _ uint64, data []byte) {
		switch field {
		case 2:
			fmt.Fprintf(&out, "thread: %s\n", data)
		case 4:
			var pc, offset uint64
			var function, file, build []byte
			protoFields(data, func(field int, value uint64, data []byte) {
				switch field {
				case 1:
					pc = value
				case 4:
					function = data
				case 5:
					offset = value
				case 6:
					file = data
				case 8:
					build = data
				}
			})
			fmt.Fprintf(&out, "  #%02d pc %016x  %s", frames, pc, file)
			if len(function) > 0 {
				fmt.Fprintf(&out, " (%s+%d)", function, offset)
			}
			if len(build) > 0 {
				fmt.Fprintf(&out, " (BuildId: %s)", build)
			}
			out.WriteByte('\n')
			frames++
		}
	})
	return out.String()
}

// protoFields calls visit with each field of a protobuf message: value is
// that of a number, data that of a string, bytes or message. It stops where
// the message is cut off.
func protoFields(message []byte, visit func(field int, value uint64, data []byte)) {
	for len(message) > 0 {
		key, n := binary.Uvarint(message)
		if n <= 0 {
			return
		}
		message = message[n:]
		var value uint64
		var data []byte
		switch key & 7 {
		case 0:
			if value, n = binary.Uvarint(message); n <= 0 {
				return
			}
		case 1:
			if n = 8; len(message) < n {
				return
			}
			value = binary.LittleEndian.Uint64(message)
		case 2:
			size, prefix := binary.Uvarint(message)
			if prefix <= 0 || size > uint64(len(message)-prefix) {
				return
			}
			n = prefix + int(size)
			data = message[prefix:n]
		case 5:
			if n = 4; len(message) < n {
				return
			}
			value = uint64(binary.LittleEndian.Uint32(message))
		default:
			return
		}
		message = message[n:]
		visit(int(key>>3), value, data)
	}
}

// anrText is the main thread's stack in an ANR's trace, which lists every
// thread, each up to a blank line.
func anrText(trace []byte) string {
	start := bytes.Index(trace, []byte("\n\"main\" "))
	if start < 0 {
		return ""
	}
	main := trace[start+1:]
	if end := bytes.Index(main, []byte("\n\n")); end >= 0 {
		main = main[:end+1]
	}
	return string(main)
}
