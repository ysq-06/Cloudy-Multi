// Copyright (c) 2023 Jixun Wu
// Ported from github.com/jixunmoe-go/qrc (MIT License) for QQ Music QRC decoding.
// Standard crypto/des cannot decrypt QQ Music QRC payloads because QQ uses a
// modified DES key schedule shift mask and table layout.

package lyrics

import "encoding/binary"

type qrcDes struct {
	subkeys [16]uint64
}

func newQRCDes(key []byte, encrypt bool) *qrcDes {
	d := &qrcDes{}
	d.setKey(key, encrypt)
	return d
}

func qrcUpdateParam(param *uint32, shiftLeft uint8) {
	shiftRight := 28 - shiftLeft
	*param = (*param << shiftLeft) | ((*param >> shiftRight) & 0xFFFFFFF0)
}

func (d *qrcDes) setKey(keyBytes []byte, encrypt bool) {
	key := binary.LittleEndian.Uint64(keyBytes)

	param := qrcMapU64(key, qrcKeyPermutationTable)
	paramC := uint32(param)
	paramD := uint32(param >> 32)

	for i, shiftLeft := range qrcKeyRndShifts {
		subkeyIdx := 15 - i
		if encrypt {
			subkeyIdx = i
		}
		qrcUpdateParam(&paramC, shiftLeft)
		qrcUpdateParam(&paramD, shiftLeft)
		d.subkeys[subkeyIdx] = qrcMapU64(qrcMakeU64(paramD, paramC), qrcKeyCompression)
	}
}

func (d *qrcDes) transformBlock(data uint64) uint64 {
	state := qrcMapU64(data, qrcIP)
	for _, key := range d.subkeys {
		state = qrcCryptProc(state, key)
	}
	state = (state >> 32) | (state << 32)
	return qrcMapU64(state, qrcIPInv)
}

func (d *qrcDes) transformBytes(data []byte) bool {
	if len(data)%8 != 0 {
		return false
	}
	for i := 0; i < len(data); i += 8 {
		v := binary.LittleEndian.Uint64(data[i : i+8])
		v = d.transformBlock(v)
		binary.LittleEndian.PutUint64(data[i:i+8], v)
	}
	return true
}

func qrcCryptProc(state, key uint64) uint64 {
	stateHi32 := uint32(state >> 32)
	stateLo32 := uint32(state)

	state = qrcMapU64(qrcMakeU64(stateHi32, stateHi32), qrcKeyExpansion)
	state ^= key

	nextLo32 := qrcSboxTransform(state)
	nextLo32 = qrcMapU32Bits(nextLo32, qrcPBox)
	nextLo32 ^= stateLo32

	return qrcMakeU64(nextLo32, stateHi32)
}

func qrcSboxTransform(state uint64) uint32 {
	var result uint32
	for i, shift := range qrcLargeStateShifts {
		sboxIdx := (state >> uint64(shift)) & 0b111111
		result = (result << 4) | uint32(qrcSboxes[i][sboxIdx])
	}
	return result
}

func qrcMakeU64(hi32, lo32 uint32) uint64 {
	return uint64(hi32)<<32 | uint64(lo32)
}

func qrcMapBit(result *uint64, src uint64, check, set uint8) {
	if (qrcShiftTableCache[check&0x3f] & src) != 0 {
		*result |= qrcShiftTableCache[set&0x3f]
	}
}

func qrcMapU32Bits(srcValue uint32, table []uint8) uint32 {
	var result uint64
	for i, v := range table {
		qrcMapBit(&result, uint64(srcValue), v, uint8(i))
	}
	return uint32(result)
}

func qrcMapU64(srcValue uint64, table []uint8) uint64 {
	midIdx := len(table) / 2
	tableLo32 := table[:midIdx]
	tableHi32 := table[midIdx:]

	var lo32, hi32 uint64
	for i, v := range tableLo32 {
		qrcMapBit(&lo32, srcValue, v, uint8(i))
	}
	for i, v := range tableHi32 {
		qrcMapBit(&hi32, srcValue, v, uint8(i))
	}
	return qrcMakeU64(uint32(hi32), uint32(lo32))
}

var qrcKeyRndShifts = []uint8{
	0x01, 0x01, 0x02, 0x02, 0x02, 0x02, 0x02, 0x02, 0x01, 0x02, 0x02, 0x02, 0x02, 0x02, 0x02, 0x01,
}

var qrcLargeStateShifts = []uint8{
	0x1a, 0x14, 0x0e, 0x08, 0x3a, 0x34, 0x2e, 0x28,
}

var qrcSboxes = [8][64]uint8{
	{14, 0, 4, 15, 13, 7, 1, 4, 2, 14, 15, 2, 11, 13, 8, 1, 3, 10, 10, 6, 6, 12, 12, 11, 5, 9, 9, 5, 0, 3, 7, 8, 4, 15, 1, 12, 14, 8, 8, 2, 13, 4, 6, 9, 2, 1, 11, 7, 15, 5, 12, 11, 9, 3, 7, 14, 3, 10, 10, 0, 5, 6, 0, 13},
	{15, 3, 1, 13, 8, 4, 14, 7, 6, 15, 11, 2, 3, 8, 4, 15, 9, 12, 7, 0, 2, 1, 13, 10, 12, 6, 0, 9, 5, 11, 10, 5, 0, 13, 14, 8, 7, 10, 11, 1, 10, 3, 4, 15, 13, 4, 1, 2, 5, 11, 8, 6, 12, 7, 6, 12, 9, 0, 3, 5, 2, 14, 15, 9},
	{10, 13, 0, 7, 9, 0, 14, 9, 6, 3, 3, 4, 15, 6, 5, 10, 1, 2, 13, 8, 12, 5, 7, 14, 11, 12, 4, 11, 2, 15, 8, 1, 13, 1, 6, 10, 4, 13, 9, 0, 8, 6, 15, 9, 3, 8, 0, 7, 11, 4, 1, 15, 2, 14, 12, 3, 5, 11, 10, 5, 14, 2, 7, 12},
	{7, 13, 13, 8, 14, 11, 3, 5, 0, 6, 6, 15, 9, 0, 10, 3, 1, 4, 2, 7, 8, 2, 5, 12, 11, 1, 12, 10, 4, 14, 15, 9, 10, 3, 6, 15, 9, 0, 0, 6, 12, 10, 11, 10, 7, 13, 13, 8, 15, 9, 1, 4, 3, 5, 14, 11, 5, 12, 2, 7, 8, 2, 4, 14},
	{2, 14, 12, 11, 4, 2, 1, 12, 7, 4, 10, 7, 11, 13, 6, 1, 8, 5, 5, 0, 3, 15, 15, 10, 13, 3, 0, 9, 14, 8, 9, 6, 4, 11, 2, 8, 1, 12, 11, 7, 10, 1, 13, 14, 7, 2, 8, 13, 15, 6, 9, 15, 12, 0, 5, 9, 6, 10, 3, 4, 0, 5, 14, 3},
	{12, 10, 1, 15, 10, 4, 15, 2, 9, 7, 2, 12, 6, 9, 8, 5, 0, 6, 13, 1, 3, 13, 4, 14, 14, 0, 7, 11, 5, 3, 11, 8, 9, 4, 14, 3, 15, 2, 5, 12, 2, 9, 8, 5, 12, 15, 3, 10, 7, 11, 0, 14, 4, 1, 10, 7, 1, 6, 13, 0, 11, 8, 6, 13},
	{4, 13, 11, 0, 2, 11, 14, 7, 15, 4, 0, 9, 8, 1, 13, 10, 3, 14, 12, 3, 9, 5, 7, 12, 5, 2, 10, 15, 6, 8, 1, 6, 1, 6, 4, 11, 11, 13, 13, 8, 12, 1, 3, 4, 7, 10, 14, 7, 10, 9, 15, 5, 6, 0, 8, 15, 0, 14, 5, 2, 9, 3, 2, 12},
	{13, 1, 2, 15, 8, 13, 4, 8, 6, 10, 15, 3, 11, 7, 1, 4, 10, 12, 9, 5, 3, 6, 14, 11, 5, 0, 0, 14, 12, 9, 7, 2, 7, 2, 11, 1, 4, 14, 1, 7, 9, 4, 12, 10, 14, 8, 2, 13, 0, 15, 6, 12, 10, 9, 13, 0, 15, 3, 3, 5, 5, 6, 8, 11},
}

var qrcPBox = []uint8{
	0x0f, 0x06, 0x13, 0x14, 0x1c, 0x0b, 0x1b, 0x10, 0x00, 0x0e, 0x16, 0x19, 0x04, 0x11, 0x1e, 0x09,
	0x01, 0x07, 0x17, 0x0d, 0x1f, 0x1a, 0x02, 0x08, 0x12, 0x0c, 0x1d, 0x05, 0x15, 0x0a, 0x03, 0x18,
}

var qrcIP = []uint8{
	0x39, 0x31, 0x29, 0x21, 0x19, 0x11, 0x09, 0x01, 0x3b, 0x33, 0x2b, 0x23, 0x1b, 0x13, 0x0b, 0x03,
	0x3d, 0x35, 0x2d, 0x25, 0x1d, 0x15, 0x0d, 0x05, 0x3f, 0x37, 0x2f, 0x27, 0x1f, 0x17, 0x0f, 0x07,
	0x38, 0x30, 0x28, 0x20, 0x18, 0x10, 0x08, 0x00, 0x3a, 0x32, 0x2a, 0x22, 0x1a, 0x12, 0x0a, 0x02,
	0x3c, 0x34, 0x2c, 0x24, 0x1c, 0x14, 0x0c, 0x04, 0x3e, 0x36, 0x2e, 0x26, 0x1e, 0x16, 0x0e, 0x06,
}

var qrcIPInv = []uint8{
	0x27, 0x07, 0x2f, 0x0f, 0x37, 0x17, 0x3f, 0x1f, 0x26, 0x06, 0x2e, 0x0e, 0x36, 0x16, 0x3e, 0x1e,
	0x25, 0x05, 0x2d, 0x0d, 0x35, 0x15, 0x3d, 0x1d, 0x24, 0x04, 0x2c, 0x0c, 0x34, 0x14, 0x3c, 0x1c,
	0x23, 0x03, 0x2b, 0x0b, 0x33, 0x13, 0x3b, 0x1b, 0x22, 0x02, 0x2a, 0x0a, 0x32, 0x12, 0x3a, 0x1a,
	0x21, 0x01, 0x29, 0x09, 0x31, 0x11, 0x39, 0x19, 0x20, 0x00, 0x28, 0x08, 0x30, 0x10, 0x38, 0x18,
}

var qrcKeyPermutationTable = []uint8{
	0x38, 0x30, 0x28, 0x20, 0x18, 0x10, 0x08, 0x00, 0x39, 0x31, 0x29, 0x21, 0x19, 0x11, 0x09, 0x01,
	0x3a, 0x32, 0x2a, 0x22, 0x1a, 0x12, 0x0a, 0x02, 0x3b, 0x33, 0x2b, 0x23, 0x3e, 0x36, 0x2e, 0x26,
	0x1e, 0x16, 0x0e, 0x06, 0x3d, 0x35, 0x2d, 0x25, 0x1d, 0x15, 0x0d, 0x05, 0x3c, 0x34, 0x2c, 0x24,
	0x1c, 0x14, 0x0c, 0x04, 0x1b, 0x13, 0x0b, 0x03,
}

var qrcKeyCompression = []uint8{
	0x0d, 0x10, 0x0a, 0x17, 0x00, 0x04, 0x02, 0x1b, 0x0e, 0x05, 0x14, 0x09, 0x16, 0x12, 0x0b, 0x03,
	0x19, 0x07, 0x0f, 0x06, 0x1a, 0x13, 0x0c, 0x01, 0x2d, 0x38, 0x23, 0x29, 0x33, 0x3b, 0x22, 0x2c,
	0x37, 0x31, 0x25, 0x34, 0x30, 0x35, 0x2b, 0x3c, 0x26, 0x39, 0x32, 0x2e, 0x36, 0x28, 0x21, 0x24,
}

var qrcKeyExpansion = []uint8{
	0x1f, 0x00, 0x01, 0x02, 0x03, 0x04, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x07, 0x08, 0x09, 0x0a,
	0x0b, 0x0c, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10, 0x0f, 0x10, 0x11, 0x12, 0x13, 0x14, 0x13, 0x14,
	0x15, 0x16, 0x17, 0x18, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f, 0x00,
}

var qrcShiftTableCache = []uint64{
	0x0000000080000000, 0x0000000040000000, 0x0000000020000000, 0x0000000010000000,
	0x0000000008000000, 0x0000000004000000, 0x0000000002000000, 0x0000000001000000,
	0x0000000000800000, 0x0000000000400000, 0x0000000000200000, 0x0000000000100000,
	0x0000000000080000, 0x0000000000040000, 0x0000000000020000, 0x0000000000010000,
	0x0000000000008000, 0x0000000000004000, 0x0000000000002000, 0x0000000000001000,
	0x0000000000000800, 0x0000000000000400, 0x0000000000000200, 0x0000000000000100,
	0x0000000000000080, 0x0000000000000040, 0x0000000000000020, 0x0000000000000010,
	0x0000000000000008, 0x0000000000000004, 0x0000000000000002, 0x0000000000000001,
	0x8000000000000000, 0x4000000000000000, 0x2000000000000000, 0x1000000000000000,
	0x0800000000000000, 0x0400000000000000, 0x0200000000000000, 0x0100000000000000,
	0x0080000000000000, 0x0040000000000000, 0x0020000000000000, 0x0010000000000000,
	0x0008000000000000, 0x0004000000000000, 0x0002000000000000, 0x0001000000000000,
	0x0000800000000000, 0x0000400000000000, 0x0000200000000000, 0x0000100000000000,
	0x0000080000000000, 0x0000040000000000, 0x0000020000000000, 0x0000010000000000,
	0x0000008000000000, 0x0000004000000000, 0x0000002000000000, 0x0000001000000000,
	0x0000000800000000, 0x0000000400000000, 0x0000000200000000, 0x0000000100000000,
}
