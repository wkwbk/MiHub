package snimux

import (
	"encoding/binary"
	"fmt"
	"io"
	"strings"
)

const (
	maxTLSRecordLen = 16384
	maxExtensionLen = 16384
)

// ExtractClientHelloSNI reads the initial TLS ClientHello record from r, returning the lowercased
// Server Name Indication (SNI) if present, along with ALL peeked bytes so the caller can replay
// the untouched handshake stream to either the matched target or the fallback upstream.
func ExtractClientHelloSNI(r io.Reader) (sni string, peeked []byte, err error) {
	hdr := make([]byte, 5)
	if _, err = io.ReadFull(r, hdr); err != nil {
		return "", nil, err
	}
	peeked = append(peeked, hdr...)

	// Record type 0x16 = Handshake
	if hdr[0] != 0x16 {
		return "", peeked, fmt.Errorf("not a TLS handshake record (type=0x%02x)", hdr[0])
	}
	recLen := int(binary.BigEndian.Uint16(hdr[3:5]))
	if recLen <= 0 || recLen > maxTLSRecordLen {
		return "", peeked, fmt.Errorf("invalid TLS record length %d", recLen)
	}

	body := make([]byte, recLen)
	if _, err = io.ReadFull(r, body); err != nil {
		// Even on partial read, caller might still want whatever arrived; append what we got if io.ReadFull returned n
		return "", peeked, err
	}
	peeked = append(peeked, body...)

	parsedSNI, parseErr := parseClientHelloSNI(body)
	return parsedSNI, peeked, parseErr
}

func parseClientHelloSNI(b []byte) (string, error) {
	// Handshake header: 1 byte msg_type (0x01 = ClientHello) + 3 bytes length
	if len(b) < 4 {
		return "", fmt.Errorf("handshake message too short")
	}
	if b[0] != 0x01 {
		return "", fmt.Errorf("not a ClientHello message (type=0x%02x)", b[0])
	}
	hsLen := int(b[1])<<16 | int(b[2])<<8 | int(b[3])
	b = b[4:]
	if hsLen > len(b) {
		return "", fmt.Errorf("truncated ClientHello payload")
	}
	b = b[:hsLen]

	// Legacy version (2) + Random (32)
	if len(b) < 34 {
		return "", fmt.Errorf("ClientHello missing version/random")
	}
	b = b[34:]

	// SessionID (1-byte length + bytes)
	if len(b) < 1 {
		return "", fmt.Errorf("ClientHello missing session ID length")
	}
	sessLen := int(b[0])
	b = b[1:]
	if len(b) < sessLen {
		return "", fmt.Errorf("ClientHello truncated session ID")
	}
	b = b[sessLen:]

	// CipherSuites (2-byte length + bytes)
	if len(b) < 2 {
		return "", fmt.Errorf("ClientHello missing cipher suites")
	}
	csLen := int(binary.BigEndian.Uint16(b[:2]))
	b = b[2:]
	if len(b) < csLen {
		return "", fmt.Errorf("ClientHello truncated cipher suites")
	}
	b = b[csLen:]

	// CompressionMethods (1-byte length + bytes)
	if len(b) < 1 {
		return "", fmt.Errorf("ClientHello missing compression methods")
	}
	cmLen := int(b[0])
	b = b[1:]
	if len(b) < cmLen {
		return "", fmt.Errorf("ClientHello truncated compression methods")
	}
	b = b[cmLen:]

	// Extensions (optional)
	if len(b) == 0 {
		return "", nil
	}
	if len(b) < 2 {
		return "", fmt.Errorf("ClientHello truncated extensions length")
	}
	extTotal := int(binary.BigEndian.Uint16(b[:2]))
	b = b[2:]
	if extTotal > maxExtensionLen || len(b) < extTotal {
		return "", fmt.Errorf("ClientHello truncated extensions")
	}
	b = b[:extTotal]

	for len(b) >= 4 {
		extType := binary.BigEndian.Uint16(b[0:2])
		extLen := int(binary.BigEndian.Uint16(b[2:4]))
		b = b[4:]
		if len(b) < extLen {
			return "", fmt.Errorf("ClientHello truncated extension 0x%04x", extType)
		}
		extData := b[:extLen]
		b = b[extLen:]

		if extType == 0x0000 { // server_name extension
			if len(extData) < 2 {
				continue
			}
			listLen := int(binary.BigEndian.Uint16(extData[:2]))
			list := extData[2:]
			if len(list) < listLen {
				continue
			}
			list = list[:listLen]
			for len(list) >= 3 {
				nameType := list[0]
				nameLen := int(binary.BigEndian.Uint16(list[1:3]))
				list = list[3:]
				if len(list) < nameLen {
					break
				}
				if nameType == 0x00 { // host_name
					return strings.ToLower(strings.TrimSpace(string(list[:nameLen]))), nil
				}
				list = list[nameLen:]
			}
		}
	}
	return "", nil
}
