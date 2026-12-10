package sfxfmt

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"

	"github.com/klauspost/compress/zstd"
)

const (
	// Magic identifies a Showcard solid-zstd self-extracting Windows installer.
	Magic = "SCSFX1\x00\x00"
	// FooterSize is the fixed 128-byte binary footer at EOF.
	FooterSize = 128
	// MaxManifestSize bounds the optional UTF-8 JSON manifest preceding the footer.
	MaxManifestSize = 1 << 20
)

var (
	ErrNoTrailer = errors.New("showcard sfx trailer not found")
	ErrCorrupt   = errors.New("showcard sfx trailer corrupt")
	ErrIntegrity = errors.New("showcard sfx payload integrity check failed")
)

// Footer describes the solid zstd stream (setup.exe || Showcard.exe) and its digests.
type Footer struct {
	StreamOffset int64
	StreamSize   int64
	StubSize     int64
	AppSize      int64
	StubSHA256   [32]byte
	AppSHA256    [32]byte
	ManifestSize int64
}

// ReadFooter parses and validates the 128-byte SCSFX1 footer at the end of r.
func ReadFooter(r io.ReaderAt, fileSize int64) (Footer, error) {
	var ft Footer
	if fileSize < FooterSize {
		return ft, ErrNoTrailer
	}
	var buf [FooterSize]byte
	if _, err := r.ReadAt(buf[:], fileSize-FooterSize); err != nil {
		return ft, err
	}
	if string(buf[120:128]) != Magic {
		return ft, ErrNoTrailer
	}
	for i := 100; i < 120; i++ {
		if buf[i] != 0 {
			return ft, ErrCorrupt
		}
	}

	ft.StreamOffset = int64(binary.LittleEndian.Uint64(buf[0:8]))
	ft.StreamSize = int64(binary.LittleEndian.Uint64(buf[8:16]))
	ft.StubSize = int64(binary.LittleEndian.Uint64(buf[16:24]))
	ft.AppSize = int64(binary.LittleEndian.Uint64(buf[24:32]))
	copy(ft.StubSHA256[:], buf[32:64])
	copy(ft.AppSHA256[:], buf[64:96])
	ft.ManifestSize = int64(binary.LittleEndian.Uint32(buf[96:100]))

	if ft.StreamOffset <= 0 || ft.StreamSize <= 0 || ft.StubSize <= 0 || ft.AppSize <= 0 || ft.ManifestSize <= 0 || ft.ManifestSize > MaxManifestSize {
		return Footer{}, ErrCorrupt
	}
	if ft.StreamOffset > fileSize || ft.StreamSize > fileSize-ft.StreamOffset {
		return Footer{}, ErrCorrupt
	}
	if ft.StreamOffset+ft.StreamSize+ft.ManifestSize+FooterSize != fileSize {
		return Footer{}, ErrCorrupt
	}
	return ft, nil
}

// EncodeFooter serializes ft into its 128-byte binary representation.
func EncodeFooter(ft Footer) [FooterSize]byte {
	var buf [FooterSize]byte
	binary.LittleEndian.PutUint64(buf[0:8], uint64(ft.StreamOffset))
	binary.LittleEndian.PutUint64(buf[8:16], uint64(ft.StreamSize))
	binary.LittleEndian.PutUint64(buf[16:24], uint64(ft.StubSize))
	binary.LittleEndian.PutUint64(buf[24:32], uint64(ft.AppSize))
	copy(buf[32:64], ft.StubSHA256[:])
	copy(buf[64:96], ft.AppSHA256[:])
	binary.LittleEndian.PutUint32(buf[96:100], uint32(ft.ManifestSize))
	copy(buf[120:128], Magic)
	return buf
}

type zstdStream struct {
	*zstd.Decoder
}

func (z zstdStream) Close() error {
	z.Decoder.Close()
	return nil
}

// OpenStream opens the solid zstd stream at [StreamOffset, StreamOffset+StreamSize).
// Uses decoder-only APIs so minimal SFX binaries never link the zstd encoder.
func OpenStream(r io.ReaderAt, ft Footer) (io.ReadCloser, error) {
	sr := io.NewSectionReader(r, ft.StreamOffset, ft.StreamSize)
	zr, err := zstd.NewReader(sr,
		zstd.WithDecoderMaxWindow(64<<20),
		zstd.WithDecoderConcurrency(1),
	)
	if err != nil {
		return nil, err
	}
	return zstdStream{zr}, nil
}

// ExtractStub decompresses ONLY the first ft.StubSize bytes of the solid stream into dst
// and verifies its SHA-256 digest without decompressing the app payload.
func ExtractStub(r io.ReaderAt, ft Footer, dst io.Writer) error {
	xr, err := OpenStream(r, ft)
	if err != nil {
		return ErrIntegrity
	}
	defer xr.Close()
	return copyExactVerified(xr, dst, ft.StubSize, ft.StubSHA256, nil)
}

// ExtractApp streams the full solid archive, verifying the stub prefix (discarded) and
// writing the app payload into dst while verifying its SHA-256 and exact zstd stream EOF.
func ExtractApp(r io.ReaderAt, ft Footer, dst io.Writer, onProgress func(done, total int64)) error {
	xr, err := OpenStream(r, ft)
	if err != nil {
		return ErrIntegrity
	}
	defer xr.Close()
	total := ft.StubSize + ft.AppSize

	var stubProgress func(int64)
	var appProgress func(int64)
	if onProgress != nil {
		stubProgress = func(done int64) { onProgress(done, total) }
		appProgress = func(done int64) { onProgress(ft.StubSize+done, total) }
	}

	if err := copyExactVerified(xr, io.Discard, ft.StubSize, ft.StubSHA256, stubProgress); err != nil {
		return err
	}
	if err := copyExactVerified(xr, dst, ft.AppSize, ft.AppSHA256, appProgress); err != nil {
		return err
	}

	// Drain to EOF so the zstd decoder validates the frame checksum/end.
	var tail [1]byte
	n, err := xr.Read(tail[:])
	if n != 0 || err != io.EOF {
		return ErrIntegrity
	}
	return nil
}

// VerifyAll verifies both stub and app payloads plus the zstd frame checksum.
func VerifyAll(r io.ReaderAt, ft Footer) error {
	return ExtractApp(r, ft, io.Discard, nil)
}

func copyExactVerified(src io.Reader, dst io.Writer, wantBytes int64, wantSum [32]byte, onStep func(done int64)) error {
	hasher := sha256.New()
	mw := io.MultiWriter(dst, hasher)
	buf := make([]byte, 64*1024)
	var done int64
	for done < wantBytes {
		want := int64(len(buf))
		if rem := wantBytes - done; rem < want {
			want = rem
		}
		n, rerr := src.Read(buf[:want])
		if n > 0 {
			if _, werr := mw.Write(buf[:n]); werr != nil {
				return werr
			}
			done += int64(n)
			if onStep != nil {
				onStep(done)
			}
		}
		if rerr == io.EOF {
			if done < wantBytes {
				return ErrIntegrity
			}
			break
		}
		if rerr != nil {
			return ErrIntegrity
		}
	}
	var gotSum [32]byte
	copy(gotSum[:], hasher.Sum(nil))
	if gotSum != wantSum {
		return ErrIntegrity
	}
	return nil
}
