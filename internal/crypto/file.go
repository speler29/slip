package crypto

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"

	"golang.org/x/crypto/chacha20poly1305"
)

// FileHeaderSize = magic(8) + version(1) + reserved(3) + chunk_size(4) = 16
const FileHeaderSize = 16

// EncryptFileStream encrypts src to a temporary file using chunked AEAD,
// then renames to dstPath. Temporary files are cleaned up on error.
func EncryptFileStream(key Key, src io.Reader, dstPath string, chunkSize int) (written int64, err error) {
	if chunkSize <= 0 {
		chunkSize = DefaultChunkSize
	}
	aead, err := chacha20poly1305.NewX(key[:])
	if err != nil {
		return 0, fmt.Errorf("aead: %w", err)
	}

	tmp, err := os.CreateTemp("", "clippy-enc-*.tmp")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	defer func() {
		tmp.Close()
		if err != nil {
			os.Remove(tmpName)
		}
	}()

	header := make([]byte, FileHeaderSize)
	copy(header[0:8], FileMagic)
	header[8] = FileFormatV1
	binary.BigEndian.PutUint32(header[12:16], uint32(chunkSize))
	if _, err = tmp.Write(header); err != nil {
		return 0, err
	}
	written = int64(FileHeaderSize)

	buf := make([]byte, chunkSize)
	ad := associatedData(FileFormatV1, TypeFile)
	for {
		n, readErr := io.ReadFull(src, buf)
		if n > 0 {
			nonce, nerr := randomNonce()
			if nerr != nil {
				err = nerr
				return
			}
			ct := aead.Seal(nil, nonce[:], buf[:n], ad)
			// chunk: nonce(24) || len(4) || ciphertext
			chunkHdr := make([]byte, NonceSize+4)
			copy(chunkHdr[:NonceSize], nonce[:])
			binary.BigEndian.PutUint32(chunkHdr[NonceSize:], uint32(len(ct)))
			if _, err = tmp.Write(chunkHdr); err != nil {
				return
			}
			if _, err = tmp.Write(ct); err != nil {
				return
			}
			written += int64(len(chunkHdr) + len(ct))
		}
		if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
			break
		}
		if readErr != nil {
			err = readErr
			return
		}
	}

	// end marker: zero nonce + zero length
	end := make([]byte, NonceSize+4)
	if _, err = tmp.Write(end); err != nil {
		return
	}
	written += int64(len(end))

	if err = tmp.Sync(); err != nil {
		return
	}
	if err = tmp.Close(); err != nil {
		return
	}
	if err = os.Rename(tmpName, dstPath); err != nil {
		os.Remove(tmpName)
		return
	}
	return written, nil
}

// DecryptFileStream decrypts a chunked encrypted file from src to dstPath.
// Verifies authenticity of every chunk before completing.
func DecryptFileStream(key Key, src io.Reader, dstPath string) (written int64, err error) {
	aead, err := chacha20poly1305.NewX(key[:])
	if err != nil {
		return 0, fmt.Errorf("aead: %w", err)
	}

	header := make([]byte, FileHeaderSize)
	if _, err = io.ReadFull(src, header); err != nil {
		return 0, ErrCorruptData
	}
	if string(header[0:8]) != FileMagic {
		return 0, ErrCorruptData
	}
	if header[8] != FileFormatV1 {
		return 0, ErrUnsupportedVer
	}
	chunkSize := binary.BigEndian.Uint32(header[12:16])
	if chunkSize == 0 || chunkSize > 16*1024*1024 {
		return 0, ErrCorruptData
	}

	tmp, err := os.CreateTemp("", "clippy-dec-*.tmp")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	defer func() {
		tmp.Close()
		if err != nil {
			os.Remove(tmpName)
		}
	}()

	ad := associatedData(FileFormatV1, TypeFile)
	chunkHdr := make([]byte, NonceSize+4)
	for {
		if _, err = io.ReadFull(src, chunkHdr); err != nil {
			err = ErrCorruptData
			return
		}
		ctLen := binary.BigEndian.Uint32(chunkHdr[NonceSize:])
		nonce := chunkHdr[:NonceSize]
		allZero := true
		for _, b := range nonce {
			if b != 0 {
				allZero = false
				break
			}
		}
		if allZero && ctLen == 0 {
			break // end marker
		}
		if ctLen < uint32(chacha20poly1305.Overhead) || ctLen > chunkSize+uint32(chacha20poly1305.Overhead)+64 {
			err = ErrCorruptData
			return
		}
		ct := make([]byte, ctLen)
		if _, err = io.ReadFull(src, ct); err != nil {
			err = ErrCorruptData
			return
		}
		pt, openErr := aead.Open(nil, nonce, ct, ad)
		if openErr != nil {
			err = ErrWrongKey
			return
		}
		n, werr := tmp.Write(pt)
		if werr != nil {
			err = werr
			return
		}
		written += int64(n)
	}

	if err = tmp.Sync(); err != nil {
		return
	}
	if err = tmp.Close(); err != nil {
		return
	}
	if err = os.Rename(tmpName, dstPath); err != nil {
		os.Remove(tmpName)
		return
	}
	return written, nil
}

// EncryptFileToTemp encrypts a file path to a temp file, returning the temp path.
// Caller must remove the temp file when done.
func EncryptFileToTemp(key Key, srcPath string) (tmpPath string, size int64, err error) {
	f, err := os.Open(srcPath)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()

	tmp, err := os.CreateTemp("", "clippy-upload-*.enc")
	if err != nil {
		return "", 0, err
	}
	tmpPath = tmp.Name()
	tmp.Close()

	size, err = EncryptFileStream(key, f, tmpPath, DefaultChunkSize)
	if err != nil {
		os.Remove(tmpPath)
		return "", 0, err
	}
	return tmpPath, size, nil
}
