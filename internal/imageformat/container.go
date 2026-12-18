// Package imageformat identifies image formats shared by the app and MCP.
package imageformat

import "encoding/binary"

// HEIF and AVIF identify their format in the ISO base media file type box.
func ContainerType(header []byte) (string, string) {
	if len(header) < 16 || string(header[4:8]) != "ftyp" {
		return "", ""
	}
	end := min(uint64(binary.BigEndian.Uint32(header[:4])), uint64(len(header)))
	var heif, heic bool
	for i := uint64(8); i+4 <= end; i += 4 {
		if i == 12 {
			continue // minor version
		}
		switch string(header[i : i+4]) {
		case "avif", "avis":
			return "image/avif", ".avif"
		case "heic", "heix", "hevc", "hevx":
			heic = true
		case "mif1", "msf1":
			heif = true
		}
	}
	if heic {
		return "image/heic", ".heic"
	}
	if heif {
		return "image/heif", ".heif"
	}
	return "", ""
}
