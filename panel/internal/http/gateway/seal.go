package gateway

import (
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"

	"golang.org/x/crypto/chacha20poly1305"
)

// A message is a run of frames under one key:
//
//	frame = length(4, big endian; the top bit marks the last frame) ciphertext
//	nonce = last(1) 0 0 0 frame number(8, big endian)
//
// The last frame is always marked, also when it is empty, so a message cut
// short is an error and not a shorter message. The first frame is a JSON
// header, the others are the body.
//
//	request  = client key(32) salt(16) frames
//	response = salt(16) frames
//
// Both keys come from X25519(client key, server key). The response has a
// salt of its own: a request sent twice must not reuse a key.
const (
	keySize   = 32
	saltSize  = 16
	chunkSize = 64 << 10
	lastFrame = 1 << 31

	infoRequest  = "c2s"
	infoResponse = "s2c"
)

var errFrame = errors.New("gateway: bad frame")

// exchange is what the keys of one request and its response are derived from.
type exchange struct {
	shared []byte
	salt   []byte // client key, server key, request salt
}

// newExchange reads the start of a request.
func newExchange(key *ecdh.PrivateKey, head []byte) (*exchange, error) {
	if len(head) != keySize+saltSize {
		return nil, errFrame
	}
	client, err := ecdh.X25519().NewPublicKey(head[:keySize])
	if err != nil {
		return nil, err
	}
	shared, err := key.ECDH(client)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 0, 2*keySize+2*saltSize)
	salt = append(salt, head[:keySize]...)
	salt = append(salt, key.PublicKey().Bytes()...)
	salt = append(salt, head[keySize:]...)
	return &exchange{shared: shared, salt: salt}, nil
}

func (e *exchange) aead(info string, more []byte) (cipher.AEAD, error) {
	salt := append(append(make([]byte, 0, len(e.salt)+len(more)), e.salt...), more...)
	key, err := hkdf.Key(sha256.New, e.shared, salt, info, chacha20poly1305.KeySize)
	if err != nil {
		return nil, err
	}
	return chacha20poly1305.New(key)
}

// response returns the salt that opens the response and the cipher for it.
func (e *exchange) response() ([]byte, cipher.AEAD, error) {
	salt := make([]byte, saltSize)
	if _, err := rand.Read(salt); err != nil {
		return nil, nil, err
	}
	aead, err := e.aead(infoResponse, salt)
	return salt, aead, err
}

func nonce(n uint64, last bool) []byte {
	b := make([]byte, chacha20poly1305.NonceSize)
	if last {
		b[0] = 1
	}
	binary.BigEndian.PutUint64(b[4:], n)
	return b
}

// frameReader decrypts a message as it arrives.
type frameReader struct {
	src  io.Reader
	aead cipher.AEAD
	n    uint64
	last bool
	rest []byte
	err  error
}

// next returns the next frame, io.EOF after the last one.
func (f *frameReader) next() ([]byte, error) {
	if f.last {
		return nil, io.EOF
	}
	var head [4]byte
	if _, err := io.ReadFull(f.src, head[:]); err != nil {
		return nil, cutShort(err)
	}
	size := binary.BigEndian.Uint32(head[:])
	last := size&lastFrame != 0
	size &^= lastFrame
	if size > uint32(chunkSize+f.aead.Overhead()) {
		return nil, errFrame
	}
	if !last && size <= uint32(f.aead.Overhead()) {
		return nil, errFrame
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(f.src, buf); err != nil {
		return nil, cutShort(err)
	}
	plain, err := f.aead.Open(buf[:0], nonce(f.n, last), buf, nil)
	if err != nil {
		return nil, errFrame
	}
	f.n++
	f.last = last
	return plain, nil
}

func (f *frameReader) Read(p []byte) (int, error) {
	for len(f.rest) == 0 {
		if f.err != nil {
			return 0, f.err
		}
		f.rest, f.err = f.next()
	}
	n := copy(p, f.rest)
	f.rest = f.rest[n:]
	return n, nil
}

func cutShort(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

// frameWriter encrypts a message.
type frameWriter struct {
	dst  io.Writer
	aead cipher.AEAD
	n    uint64
	buf  []byte
}

func (f *frameWriter) write(plain []byte, last bool) error {
	size := uint32(len(plain) + f.aead.Overhead())
	if last {
		size |= lastFrame
	}
	f.buf = binary.BigEndian.AppendUint32(f.buf[:0], size)
	f.buf = f.aead.Seal(f.buf, nonce(f.n, last), plain, nil)
	f.n++
	_, err := f.dst.Write(f.buf)
	return err
}
