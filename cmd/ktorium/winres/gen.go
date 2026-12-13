//go:build ignore

// The PE resource, COFF, and version block encoders are adapted from MyGo.
// MIT License
//
// Copyright (c) 2026 MyGo contributors
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.

package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/image/draw"
)

const languageID = 0x0409 // en-US

func main() {
	log.SetFlags(0)
	version := flag.String("version", "0.1.0", "release version (with an optional v prefix)")
	iconDir := flag.String("icons", "", "optional directory for installer ICO files")
	msixDir := flag.String("msix", "", "optional directory for MSIX PNG assets")
	flag.Parse()
	if err := generate(strings.TrimPrefix(*version, "v"), *iconDir, *msixDir); err != nil {
		log.Fatal(err)
	}
}

// generate runs from cmd/ktorium via go generate.
func generate(version, iconDir, msixDir string) error {
	base, _, _ := strings.Cut(version, "+")
	base, _, prerelease := strings.Cut(base, "-")
	parts := strings.Split(base, ".")
	var versionParts [3]uint16
	if len(parts) != len(versionParts) {
		return fmt.Errorf("invalid release version %q (expected major.minor.patch)", version)
	}
	for i, part := range parts {
		value, err := strconv.ParseUint(part, 10, 16)
		if err != nil {
			return fmt.Errorf("invalid release version %q: %w", version, err)
		}
		versionParts[i] = uint16(value)
	}

	logo, err := readIconPNG("winres/ktorium_logo.png")
	if err != nil {
		return err
	}

	icons, group, err := iconResources(logo)
	if err != nil {
		return err
	}
	if iconDir != "" || msixDir != "" {
		document, err := readIconPNG("winres/ktr_document.png")
		if err != nil {
			return err
		}
		if msixDir != "" {
			if err := writeMSIXAssets(msixDir, logo, document); err != nil {
				return err
			}
		}
		if iconDir != "" {
			docIcons, docGroup, err := iconResources(document)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(iconDir, 0755); err != nil {
				return err
			}
			if err := writeICO(filepath.Join(iconDir, "Ktorium.ico"), icons, group); err != nil {
				return err
			}
			if err := writeICO(filepath.Join(iconDir, "ktr_document.ico"), docIcons, docGroup); err != nil {
				return err
			}
		}
	}
	const (
		rtIcon      = 3
		rtGroupIcon = 14
		rtVersion   = 16
	)
	resources := map[uint16]map[uint16][]byte{
		rtIcon:      icons,
		rtGroupIcon: {1: group}, // MyGo loads icon group 1.
		rtVersion:   {1: versionInfo(version, versionParts, prerelease)},
	}
	for _, arch := range []struct {
		name                string
		machine, relocation uint16
	}{
		{"amd64", 0x8664, 0x0003}, // IMAGE_REL_AMD64_ADDR32NB
		{"arm64", 0xAA64, 0x0002}, // IMAGE_REL_ARM64_ADDR32NB
	} {
		object := winresSyso(resources, arch.machine, arch.relocation)
		if err := os.WriteFile("ktorium_windows_"+arch.name+".syso", object, 0644); err != nil {
			return err
		}
	}
	return nil
}

func writeMSIXAssets(dir string, logo, document image.Image) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	write := func(name string, width, height int, src image.Image) error {
		img := image.NewNRGBA(image.Rect(0, 0, width, height))
		size := min(width, height)
		x, y := (width-size)/2, (height-size)/2
		draw.CatmullRom.Scale(img, image.Rect(x, y, x+size, y+size), src, src.Bounds(), draw.Src, nil)
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, img); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, name+".png"), encoded.Bytes(), 0644)
	}
	for _, asset := range []struct {
		name          string
		width, height int
		scales        []int
	}{
		{"Square44x44Logo", 44, 44, []int{100, 125, 150, 200, 400}},
		{"Square150x150Logo", 150, 150, []int{100, 200}},
		{"Wide310x150Logo", 310, 150, []int{100, 200}},
		{"StoreLogo", 50, 50, []int{100, 200}},
	} {
		for _, scale := range asset.scales {
			if err := write(fmt.Sprintf("%s.scale-%d", asset.name, scale), asset.width*scale/100, asset.height*scale/100, logo); err != nil {
				return err
			}
		}
	}
	for _, asset := range []struct {
		name string
		src  image.Image
	}{
		{"Square44x44Logo", logo},
		{"KtrFile", document},
	} {
		for _, size := range []int{16, 24, 32, 48, 256} {
			for _, suffix := range []string{"", "_altform-unplated"} {
				if err := write(fmt.Sprintf("%s.targetsize-%d%s", asset.name, size, suffix), size, size, asset.src); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func readIconPNG(path string) (image.Image, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	icon, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	if icon.Bounds().Dx() != icon.Bounds().Dy() {
		return nil, fmt.Errorf("%s must be square, got %v", path, icon.Bounds())
	}
	return icon, nil
}

// An ICO directory uses the same image metadata as a PE icon group,
// but stores a 32-bit file offset in place of each 16-bit resource ID.
func writeICO(path string, icons map[uint16][]byte, group []byte) error {
	const headerSize, groupEntrySize, icoEntrySize = 6, 14, 16
	var file, images bytes.Buffer
	file.Write(group[:headerSize])
	offset := headerSize + icoEntrySize*len(icons)
	for i := headerSize; i < len(group); i += groupEntrySize {
		entry := group[i : i+groupEntrySize]
		payload := icons[binary.LittleEndian.Uint16(entry[12:])]
		file.Write(entry[:12])
		_ = binary.Write(&file, binary.LittleEndian, uint32(offset+images.Len()))
		images.Write(payload)
	}
	file.Write(images.Bytes())
	return os.WriteFile(path, file.Bytes(), 0644)
}

func iconResources(logo image.Image) (map[uint16][]byte, []byte, error) {
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 256}
	icons := make(map[uint16][]byte, len(sizes))
	var group bytes.Buffer
	le := binary.LittleEndian
	_ = binary.Write(&group, le, [3]uint16{0, 1, uint16(len(sizes))})
	for i, size := range sizes {
		icon := image.NewNRGBA(image.Rect(0, 0, size, size))
		draw.CatmullRom.Scale(icon, icon.Bounds(), logo, logo.Bounds(), draw.Src, nil)

		var payload []byte
		if size == 256 {
			var encoded bytes.Buffer
			if err := png.Encode(&encoded, icon); err != nil {
				return nil, nil, fmt.Errorf("encode %d px icon: %w", size, err)
			}
			payload = encoded.Bytes()
		} else {
			payload = iconBitmap(icon)
		}
		id := uint16(i + 1)
		icons[id] = payload
		dim := byte(size) // 0 encodes 256 in an icon group.
		group.Write([]byte{dim, dim, 0, 0})
		_ = binary.Write(&group, le, [2]uint16{1, 32})
		_ = binary.Write(&group, le, uint32(len(payload)))
		_ = binary.Write(&group, le, id)
	}
	return icons, group.Bytes(), nil
}

// iconBitmap stores small icons as 32-bit Windows DIBs with an AND mask.
func iconBitmap(icon *image.NRGBA) []byte {
	const headerSize = 40
	size := icon.Bounds().Dx()
	pixelBytes := 4 * size * size
	maskStride := ((size + 31) / 32) * 4
	bitmap := make([]byte, headerSize+pixelBytes+maskStride*size)
	le := binary.LittleEndian
	le.PutUint32(bitmap[0:], headerSize)
	le.PutUint32(bitmap[4:], uint32(size))
	le.PutUint32(bitmap[8:], uint32(2*size)) // Height includes both pixel and mask rows.
	le.PutUint16(bitmap[12:], 1)             // Planes
	le.PutUint16(bitmap[14:], 32)            // Bits per pixel
	for y := range size {
		row := size - 1 - y // DIB rows are ordered bottom-up.
		for x := range size {
			c := icon.NRGBAAt(x, y)
			at := headerSize + (row*size+x)*4
			bitmap[at], bitmap[at+1], bitmap[at+2], bitmap[at+3] = c.B, c.G, c.R, c.A
			if c.A == 0 {
				bitmap[headerSize+pixelBytes+row*maskStride+x/8] |= 0x80 >> (x % 8)
			}
		}
	}
	return bitmap
}

// winresSyso builds the COFF object linked by Go into the Windows executable.
func winresSyso(res map[uint16]map[uint16][]byte, machine, relocation uint16) []byte {
	// The resource section: three levels of directories (type, id,
	// language), the data entries, then the data. Directory entries point
	// to subdirectories by section offset; data entries hold relative
	// virtual addresses, which the linker computes from relocations.
	types := sortedKeys(res)
	dirSize := func(n int) int { return 16 + 8*n }
	size := dirSize(len(types))
	for _, t := range types {
		size += dirSize(len(res[t])) + len(res[t])*dirSize(1)
	}
	entriesAt := size
	count := 0
	for _, t := range types {
		count += len(res[t])
	}
	dataAt := entriesAt + 16*count

	raw := make([]byte, dataAt)
	le := binary.LittleEndian
	dir := func(at, n int) {
		le.PutUint16(raw[at+14:], uint16(n)) // NumberOfIdEntries
	}
	var relocs []uint32
	var data bytes.Buffer
	dir(0, len(types))
	next := dirSize(len(types))
	entry := entriesAt
	for i, t := range types {
		le.PutUint32(raw[16+8*i:], uint32(t))
		le.PutUint32(raw[16+8*i+4:], uint32(next)|0x80000000)
		ids := sortedKeys(res[t])
		idDir := next
		dir(idDir, len(ids))
		next += dirSize(len(ids))
		for j, id := range ids {
			le.PutUint32(raw[idDir+16+8*j:], uint32(id))
			le.PutUint32(raw[idDir+16+8*j+4:], uint32(next)|0x80000000)
			dir(next, 1)
			le.PutUint32(raw[next+16:], uint32(languageID))
			le.PutUint32(raw[next+20:], uint32(entry))
			next += dirSize(1)

			for data.Len()%8 != 0 {
				data.WriteByte(0)
			}
			le.PutUint32(raw[entry:], uint32(dataAt+data.Len())) // OffsetToData
			le.PutUint32(raw[entry+4:], uint32(len(res[t][id])))
			relocs = append(relocs, uint32(entry))
			entry += 16
			data.Write(res[t][id])
		}
	}
	raw = append(raw, data.Bytes()...)
	for len(raw)%4 != 0 {
		raw = append(raw, 0)
	}

	var out bytes.Buffer
	const headerSize, sectionHeaderSize = 20, 40
	rawAt := headerSize + sectionHeaderSize
	relocAt := rawAt + len(raw)
	symbolsAt := relocAt + 10*len(relocs)
	_ = binary.Write(&out, le, struct {
		Machine, Sections                   uint16
		Time, Symbols, SymbolCount          uint32
		OptionalHeaderSize, Characteristics uint16
	}{machine, 1, 0, uint32(symbolsAt), 1, 0, 0})
	_ = binary.Write(&out, le, struct {
		Name                                        [8]byte
		VirtualSize, VirtualAddress, RawSize, RawAt uint32
		RelocAt, LineNumbersAt                      uint32
		Relocs, LineNumbers                         uint16
		Characteristics                             uint32
	}{[8]byte{'.', 'r', 's', 'r', 'c'}, 0, 0, uint32(len(raw)), uint32(rawAt), uint32(relocAt), 0, uint16(len(relocs)), 0, 0x40000040})
	out.Write(raw)
	for _, r := range relocs {
		_ = binary.Write(&out, le, r)         // VirtualAddress
		_ = binary.Write(&out, le, uint32(0)) // symbol 0: the section
		_ = binary.Write(&out, le, relocation)
	}
	// The section symbol, then an empty string table.
	out.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(&out, le, uint32(0)) // Value
	_ = binary.Write(&out, le, uint16(1)) // SectionNumber
	_ = binary.Write(&out, le, uint16(0)) // Type
	out.Write([]byte{3, 0})               // IMAGE_SYM_CLASS_STATIC, no aux symbols
	_ = binary.Write(&out, le, uint32(4))
	return out.Bytes()
}

func sortedKeys[V any](m map[uint16]V) []uint16 {
	keys := make([]uint16, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func versionInfo(version string, parts [3]uint16, prerelease bool) []byte {
	const name = "Ktorium"
	fixed := make([]byte, 52)
	le := binary.LittleEndian
	le.PutUint32(fixed[0:], 0xFEEF04BD)                            // dwSignature
	le.PutUint32(fixed[4:], 0x00010000)                            // dwStrucVersion
	le.PutUint32(fixed[8:], uint32(parts[0])<<16|uint32(parts[1])) // dwFileVersionMS
	le.PutUint32(fixed[12:], uint32(parts[2])<<16)                 // dwFileVersionLS (build number 0)
	copy(fixed[16:24], fixed[8:16])                                // dwProductVersion
	le.PutUint32(fixed[24:], 0x3F)                                 // dwFileFlagsMask
	if prerelease {
		le.PutUint32(fixed[28:], 0x2) // VS_FF_PRERELEASE
	}
	le.PutUint32(fixed[32:], 0x00040004) // VOS_NT_WINDOWS32
	le.PutUint32(fixed[36:], 1)          // VFT_APP

	const unicodeCodePage = 1200
	table := verNode{key: fmt.Sprintf("%04x%04x", languageID, unicodeCodePage), text: true}
	for _, s := range [][2]string{
		{"FileDescription", name},
		{"FileVersion", version},
		{"ProductName", name},
		{"ProductVersion", version},
	} {
		units := utf16.Encode([]rune(s[1] + "\x00"))
		value := make([]byte, 0, 2*len(units))
		for _, unit := range units {
			value = le.AppendUint16(value, unit)
		}
		table.children = append(table.children, verNode{key: s[0], text: true, value: value, valueLen: len(units)})
	}
	translation := le.AppendUint16(nil, languageID)
	translation = le.AppendUint16(translation, unicodeCodePage)
	root := verNode{key: "VS_VERSION_INFO", value: fixed, valueLen: len(fixed), children: []verNode{
		{key: "StringFileInfo", text: true, children: []verNode{table}},
		{key: "VarFileInfo", text: true, children: []verNode{{key: "Translation", value: translation, valueLen: len(translation)}}},
	}}
	return root.encode()
}

// verNode is a node of a version resource: a length, the length of its
// value, its type, a UTF-16 key, the value and child nodes, each aligned
// on 32 bits.
type verNode struct {
	key      string
	text     bool
	value    []byte
	valueLen int // in bytes for binary values, in characters for text
	children []verNode
}

func (n verNode) encode() []byte {
	b := make([]byte, 6)
	for _, u := range utf16.Encode([]rune(n.key + "\x00")) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	pad := func() {
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
	}
	pad()
	b = append(b, n.value...)
	for _, child := range n.children {
		pad()
		b = append(b, child.encode()...)
	}
	binary.LittleEndian.PutUint16(b[0:], uint16(len(b)))
	binary.LittleEndian.PutUint16(b[2:], uint16(n.valueLen))
	if n.text {
		binary.LittleEndian.PutUint16(b[4:], 1)
	}
	return b
}
