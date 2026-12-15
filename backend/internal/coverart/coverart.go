// Package coverart reads the artwork embedded in audio files and turns
// arbitrary image bytes into a format the library stores (JPEG or PNG).
//
// FLAC pictures are read natively from the METADATA_BLOCK_PICTURE blocks:
// ffmpeg refuses FLAC pictures whose MIME type it does not know (for
// example image/webp), and avoiding a process per track keeps library
// scans cheap. Other containers go through ffmpeg with a stream copy, so
// the original bytes are kept instead of being re-encoded.
package coverart

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// MaxBytes caps the size of an extracted or normalized cover (10 MB, the
// same limit as uploads).
const MaxBytes = 10 << 20

// ErrNoCover is returned when a file carries no embedded picture.
var ErrNoCover = errors.New("coverart: no embedded picture")

// Extract returns the embedded cover of the audio file at path, normalized
// to JPEG or PNG, and the file extension to store it under ("jpg" or
// "png"). It returns ErrNoCover when the file has no picture.
func Extract(path string) ([]byte, string, error) {
	var (
		data []byte
		err  error
	)
	if strings.EqualFold(filepath.Ext(path), ".flac") {
		data, err = flacPicture(path)
	} else {
		data, err = ffmpegPicture(path)
	}
	if err != nil {
		return nil, "", err
	}
	return Normalize(data)
}

// Normalize returns data unchanged when it is a JPEG or PNG, and otherwise
// re-encodes it to PNG with ffmpeg (WebP thumbnails, GIF, BMP...). PNG is
// used for the re-encode because its encoder accepts every pixel format,
// unlike MJPEG, which rejects limited-range YUV on recent ffmpeg builds.
func Normalize(data []byte) ([]byte, string, error) {
	if len(data) == 0 {
		return nil, "", ErrNoCover
	}
	if len(data) > MaxBytes {
		return nil, "", fmt.Errorf("coverart: picture too large (%d bytes)", len(data))
	}
	if ext := StoredExt(data); ext != "" {
		return data, ext, nil
	}
	cmd := exec.Command("ffmpeg", "-v", "error", "-i", "pipe:0",
		"-frames:v", "1", "-c:v", "png", "-f", "image2pipe", "-")
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, "", fmt.Errorf("coverart: re-encode %s: %w: %s", http.DetectContentType(data), err, strings.TrimSpace(stderr.String()))
	}
	if len(out) == 0 || len(out) > MaxBytes || StoredExt(out) != "png" {
		return nil, "", fmt.Errorf("coverart: unexpected re-encode output (%d bytes)", len(out))
	}
	return out, "png", nil
}

// StoredExt reports the extension a picture is stored under: "jpg" for
// JPEG, "png" for PNG and "" for anything else.
func StoredExt(data []byte) string {
	switch http.DetectContentType(data) {
	case "image/jpeg":
		return "jpg"
	case "image/png":
		return "png"
	}
	return ""
}

// ffmpegPicture copies the first video stream (the attached picture) of
// path without re-encoding it.
func ffmpegPicture(path string) ([]byte, error) {
	//nolint:gosec // G204 - ffmpeg is a fixed binary; path is a library file passed as the -i option value
	cmd := exec.Command("ffmpeg", "-v", "error", "-i", path,
		"-an", "-map", "0:v:0?", "-frames:v", "1", "-c:v", "copy", "-f", "image2pipe", "-")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("coverart: ffmpeg: %w", err)
	}
	if len(out) == 0 {
		return nil, ErrNoCover
	}
	if len(out) > MaxBytes {
		return nil, fmt.Errorf("coverart: picture too large (%d bytes)", len(out))
	}
	return out, nil
}

// FLAC metadata block types and picture types used below.
const (
	flacBlockPicture = 6
	pictureFront     = 3
)

// flacPicture reads the METADATA_BLOCK_PICTURE blocks of a FLAC file and
// returns the front cover, or the first picture when none is marked as
// the front cover.
func flacPicture(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // G304 - path is a library file under the music dir
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return readFLACPicture(bufio.NewReader(f))
}

// readFLACPicture implements flacPicture over a reader.
func readFLACPicture(r io.Reader) ([]byte, error) {
	var magic [4]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil {
		return nil, fmt.Errorf("coverart: read flac header: %w", err)
	}
	// An ID3v2 tag in front of the stream is not standard but happens.
	if string(magic[:3]) == "ID3" {
		var rest [6]byte
		if _, err := io.ReadFull(r, rest[:]); err != nil {
			return nil, fmt.Errorf("coverart: read id3 header: %w", err)
		}
		size := int64(rest[2]&0x7f)<<21 | int64(rest[3]&0x7f)<<14 | int64(rest[4]&0x7f)<<7 | int64(rest[5]&0x7f)
		if _, err := io.CopyN(io.Discard, r, size); err != nil {
			return nil, fmt.Errorf("coverart: skip id3 tag: %w", err)
		}
		if _, err := io.ReadFull(r, magic[:]); err != nil {
			return nil, fmt.Errorf("coverart: read flac header: %w", err)
		}
	}
	if string(magic[:]) != "fLaC" {
		return nil, errors.New("coverart: not a flac stream")
	}

	var first []byte
	for {
		var hdr [4]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return nil, fmt.Errorf("coverart: read block header: %w", err)
		}
		last := hdr[0]&0x80 != 0
		typ := hdr[0] & 0x7f
		length := int64(hdr[1])<<16 | int64(hdr[2])<<8 | int64(hdr[3])
		if typ != flacBlockPicture {
			if _, err := io.CopyN(io.Discard, r, length); err != nil {
				return nil, fmt.Errorf("coverart: skip block: %w", err)
			}
		} else {
			if length > MaxBytes+64<<10 {
				return nil, fmt.Errorf("coverart: picture block too large (%d bytes)", length)
			}
			block := make([]byte, length)
			if _, err := io.ReadFull(r, block); err != nil {
				return nil, fmt.Errorf("coverart: read picture block: %w", err)
			}
			picType, data, err := parsePictureBlock(block)
			if err != nil {
				return nil, err
			}
			if picType == pictureFront && len(data) > 0 {
				return data, nil
			}
			if first == nil && len(data) > 0 {
				first = data
			}
		}
		if last {
			break
		}
	}
	if first == nil {
		return nil, ErrNoCover
	}
	return first, nil
}

// parsePictureBlock decodes one METADATA_BLOCK_PICTURE body and returns
// the picture type and the image bytes.
func parsePictureBlock(b []byte) (uint32, []byte, error) {
	rd := bytes.NewReader(b)
	var picType uint32
	if err := binary.Read(rd, binary.BigEndian, &picType); err != nil {
		return 0, nil, fmt.Errorf("coverart: picture type: %w", err)
	}
	// MIME type and description are length-prefixed strings.
	for range 2 {
		var n uint32
		if err := binary.Read(rd, binary.BigEndian, &n); err != nil {
			return 0, nil, fmt.Errorf("coverart: picture field length: %w", err)
		}
		if int64(n) > int64(rd.Len()) {
			return 0, nil, errors.New("coverart: truncated picture block")
		}
		if _, err := rd.Seek(int64(n), io.SeekCurrent); err != nil {
			return 0, nil, err
		}
	}
	// Width, height, depth and colour count.
	if _, err := rd.Seek(16, io.SeekCurrent); err != nil {
		return 0, nil, err
	}
	var n uint32
	if err := binary.Read(rd, binary.BigEndian, &n); err != nil {
		return 0, nil, fmt.Errorf("coverart: picture data length: %w", err)
	}
	if int64(n) > int64(rd.Len()) {
		return 0, nil, errors.New("coverart: truncated picture data")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(rd, data); err != nil {
		return 0, nil, err
	}
	return picType, data, nil
}
