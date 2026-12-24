package deco

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"math/big"
	"strings"
)

var errBadReply = errors.New("unreadable reply")

// publicKey encrypts the way the Deco web page does. The signing key has only
// 512 bits, which crypto/rsa refuses, so the PKCS #1 v1.5 padding is done here.
type publicKey struct{ n, e *big.Int }

func parsePublicKey(parts []string) (publicKey, error) {
	if len(parts) != 2 {
		return publicKey{}, errBadReply
	}
	n, okN := new(big.Int).SetString(parts[0], 16)
	e, okE := new(big.Int).SetString(parts[1], 16)
	if !okN || !okE || n.BitLen() < 256 || n.BitLen() > 8192 || e.Sign() <= 0 {
		return publicKey{}, errBadReply
	}
	return publicKey{n, e}, nil
}

// encrypt splits long input into blocks and returns their hex, one after the other.
func (k publicKey) encrypt(plain string) (string, error) {
	size := (k.n.BitLen() + 7) / 8
	var out strings.Builder
	for len(plain) > 0 {
		part := plain[:min(len(plain), size-11)]
		plain = plain[len(part):]
		block := make([]byte, size)
		block[1] = 2
		pad := block[2 : size-len(part)-1]
		if _, err := rand.Read(pad); err != nil {
			return "", err
		}
		for i := range pad {
			for pad[i] == 0 {
				if _, err := rand.Read(pad[i : i+1]); err != nil {
					return "", err
				}
			}
		}
		copy(block[size-len(part):], part)
		c := new(big.Int).Exp(new(big.Int).SetBytes(block), k.e, k.n)
		out.WriteString(hex.EncodeToString(c.FillBytes(make([]byte, size))))
	}
	return out.String(), nil
}

// sessionKey is the AES key and IV the client picks for one login, 16 digits each.
type sessionKey struct{ key, iv string }

func newSessionKey() (sessionKey, error) {
	low := new(big.Int).Exp(big.NewInt(10), big.NewInt(15), nil)
	span := new(big.Int).Mul(low, big.NewInt(9))
	var out [2]string
	for i := range out {
		n, err := rand.Int(rand.Reader, span)
		if err != nil {
			return sessionKey{}, err
		}
		out[i] = n.Add(n, low).String()
	}
	return sessionKey{out[0], out[1]}, nil
}

func (s sessionKey) seal(plain []byte) (string, error) {
	block, err := aes.NewCipher([]byte(s.key))
	if err != nil {
		return "", err
	}
	n := aes.BlockSize - len(plain)%aes.BlockSize
	buf := append(bytes.Clone(plain), bytes.Repeat([]byte{byte(n)}, n)...)
	cipher.NewCBCEncrypter(block, []byte(s.iv)).CryptBlocks(buf, buf)
	return base64.StdEncoding.EncodeToString(buf), nil
}

func (s sessionKey) open(sealed string) ([]byte, error) {
	block, err := aes.NewCipher([]byte(s.key))
	if err != nil {
		return nil, err
	}
	buf, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(buf) == 0 || len(buf)%aes.BlockSize != 0 {
		return nil, errBadReply
	}
	cipher.NewCBCDecrypter(block, []byte(s.iv)).CryptBlocks(buf, buf)
	n := int(buf[len(buf)-1])
	if n == 0 || n > aes.BlockSize {
		return nil, errBadReply
	}
	return buf[:len(buf)-n], nil
}

// credentialHash is part of every signature. The device defines it as MD5.
func credentialHash(password string) string {
	sum := md5.Sum([]byte("admin" + password))
	return hex.EncodeToString(sum[:])
}
