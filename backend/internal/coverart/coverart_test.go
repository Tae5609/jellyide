package coverart

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

var (
	jpegBytes = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{1}, 32)...)
	pngBytes  = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{2}, 32)...)
)

// pictureBlock builds a METADATA_BLOCK_PICTURE body.
func pictureBlock(picType uint32, mime string, data []byte) []byte {
	var b bytes.Buffer
	w := func(v uint32) { _ = binary.Write(&b, binary.BigEndian, v) }
	w(picType)
	w(uint32(len(mime))) //nolint:gosec // G115 - test fixture sizes are tiny
	b.WriteString(mime)
	w(0) // description
	w(64)
	w(64)
	w(24)
	w(0)
	w(uint32(len(data))) //nolint:gosec // G115 - test fixture sizes are tiny
	b.Write(data)
	return b.Bytes()
}

// flacFile builds a minimal FLAC header stream with a STREAMINFO block
// followed by the given picture blocks.
func flacFile(pictures ...[]byte) []byte {
	var b bytes.Buffer
	b.WriteString("fLaC")
	block := func(typ byte, last bool, body []byte) {
		h := typ
		if last {
			h |= 0x80
		}
		n := uint32(len(body)) //nolint:gosec // test fixture bodies are tiny
		b.Write([]byte{h, byte(n >> 16), byte(n >> 8), byte(n)})
		b.Write(body)
	}
	block(0, len(pictures) == 0, make([]byte, 34))
	for i, p := range pictures {
		block(flacBlockPicture, i == len(pictures)-1, p)
	}
	return b.Bytes()
}

func TestReadFLACPicturePrefersFrontCover(t *testing.T) {
	stream := flacFile(
		pictureBlock(4, "image/png", pngBytes),
		pictureBlock(pictureFront, "image/jpeg", jpegBytes),
	)
	got, err := readFLACPicture(bytes.NewReader(stream))
	if err != nil {
		t.Fatalf("readFLACPicture: %v", err)
	}
	if !bytes.Equal(got, jpegBytes) {
		t.Fatalf("got %d bytes, want the front cover", len(got))
	}
}

func TestReadFLACPictureFallsBackToFirst(t *testing.T) {
	stream := flacFile(pictureBlock(0, "image/png", pngBytes))
	got, err := readFLACPicture(bytes.NewReader(stream))
	if err != nil {
		t.Fatalf("readFLACPicture: %v", err)
	}
	if !bytes.Equal(got, pngBytes) {
		t.Fatalf("got %d bytes, want the only picture", len(got))
	}
}

func TestReadFLACPictureNone(t *testing.T) {
	_, err := readFLACPicture(bytes.NewReader(flacFile()))
	if !errors.Is(err, ErrNoCover) {
		t.Fatalf("err = %v, want ErrNoCover", err)
	}
}

func TestReadFLACPictureRejectsGarbage(t *testing.T) {
	if _, err := readFLACPicture(bytes.NewReader([]byte("OggS....."))); err == nil {
		t.Fatal("want an error for a non-flac stream")
	}
	truncated := flacFile(pictureBlock(pictureFront, "image/jpeg", jpegBytes))
	if _, err := readFLACPicture(bytes.NewReader(truncated[:len(truncated)-10])); err == nil {
		t.Fatal("want an error for a truncated picture block")
	}
}

func TestExtractFLACKeepsOriginalBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "song.flac")
	if err := os.WriteFile(path, flacFile(pictureBlock(pictureFront, "image/png", pngBytes)), 0o600); err != nil {
		t.Fatal(err)
	}
	data, ext, err := Extract(path)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if ext != "png" || !bytes.Equal(data, pngBytes) {
		t.Fatalf("ext=%s len=%d, want the PNG unchanged", ext, len(data))
	}
}

func TestNormalize(t *testing.T) {
	if _, ext, err := Normalize(jpegBytes); err != nil || ext != "jpg" {
		t.Fatalf("jpeg: ext=%s err=%v", ext, err)
	}
	if _, ext, err := Normalize(pngBytes); err != nil || ext != "png" {
		t.Fatalf("png: ext=%s err=%v", ext, err)
	}
	if _, _, err := Normalize(nil); !errors.Is(err, ErrNoCover) {
		t.Fatalf("empty: err=%v, want ErrNoCover", err)
	}
}

// TestExtractWebPInFLAC is the regression test for YouTube thumbnails
// embedded as WebP: ffmpeg cannot even open such a FLAC picture, so the
// native reader plus a PNG re-encode must handle it.
func TestExtractWebPInFLAC(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	webp := filepath.Join(dir, "t.webp")
	//nolint:gosec // G204 - test fixture generation with fixed args
	if out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "color=c=blue:s=32x32",
		"-frames:v", "1", webp).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg cannot write webp: %v: %s", err, out)
	}
	raw, err := os.ReadFile(webp) //nolint:gosec // G304 - test temp dir
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "song.flac")
	if err := os.WriteFile(path, flacFile(pictureBlock(pictureFront, "image/webp", raw)), 0o600); err != nil {
		t.Fatal(err)
	}
	data, ext, err := Extract(path)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if ext != "png" || StoredExt(data) != "png" {
		t.Fatalf("ext=%s, want a PNG re-encode", ext)
	}
}

func TestExtractMP3AttachedPicture(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	path := filepath.Join(t.TempDir(), "song.mp3")
	//nolint:gosec // G204 - test fixture generation with fixed args
	if out, err := exec.Command("ffmpeg", "-v", "error", "-y",
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono", "-t", "1",
		"-f", "lavfi", "-i", "color=c=red:s=64x64:d=1",
		"-map", "0:a", "-map", "1:v", "-c:v", "png", "-frames:v", "1",
		"-disposition:v", "attached_pic", "-id3v2_version", "3", path).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg fixture: %v: %s", err, out)
	}
	_, ext, err := Extract(path)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if ext != "png" {
		t.Fatalf("ext = %s, want png (stream copy, no re-encode)", ext)
	}
}
