package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/netip"
)

const joinCodeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
const joinCodeLength = 8

type joinCodes struct {
	cipher   cipher.AEAD
	indexKey []byte
	entries  map[[32]byte][]byte
}

func newJoinCodes(secret string) (*joinCodes, error) {
	key := make([]byte, 32)
	if secret == "" {
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
	} else {
		var err error
		key, err = base64.StdEncoding.DecodeString(secret)
		if err != nil || len(key) != 32 {
			return nil, errors.New("YARD_JOIN_CODE_KEY must be a base64-encoded 32-byte key")
		}
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	indexKey := hmac.New(sha256.New, key)
	indexKey.Write([]byte("bounty-yard join code index"))
	return &joinCodes{cipher: aead, indexKey: indexKey.Sum(nil), entries: make(map[[32]byte][]byte)}, nil
}

func (c *joinCodes) index(code string) (index [32]byte) {
	mac := hmac.New(sha256.New, c.indexKey)
	mac.Write([]byte(code))
	mac.Sum(index[:0])
	return index
}

// Each encrypted destination contains the server socket IP and a random room ID.
// The live room table uses a digest of that destination as its key.
func (c *joinCodes) issue(ip netip.Addr) (string, [32]byte, error) {
	var destination [32]byte
	addr := ip.As16()
	copy(destination[:16], addr[:])
	if _, err := rand.Read(destination[16:]); err != nil {
		return "", [32]byte{}, err
	}
	for {
		var raw [joinCodeLength]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return "", [32]byte{}, err
		}
		for i, value := range raw {
			raw[i] = joinCodeAlphabet[value%byte(len(joinCodeAlphabet))]
		}
		code := string(raw[:])
		index := c.index(code)
		if _, exists := c.entries[index]; !exists {
			c.entries[index] = c.cipher.Seal(nil, nil, destination[:], index[:])
			return code, sha256.Sum256(destination[:]), nil
		}
	}
}

func (c *joinCodes) resolve(code string) ([32]byte, bool) {
	if len(code) == joinCodeLength {
		index := c.index(code)
		if sealed := c.entries[index]; sealed != nil {
			if destination, err := c.cipher.Open(nil, nil, sealed, index[:]); err == nil {
				return sha256.Sum256(destination), true
			}
		}
	}
	return [32]byte{}, false
}

func serverIP(r *http.Request) netip.Addr {
	if local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok && local != nil {
		if ip, ok := netip.AddrFromSlice(local.IP); ok {
			return ip.Unmap()
		}
	}
	// The in-browser Go engine also uses the room API, without a network socket.
	return netip.AddrFrom4([4]byte{127, 0, 0, 1})
}
