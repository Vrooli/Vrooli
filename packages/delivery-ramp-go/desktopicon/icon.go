// Package desktopicon checks desktop artwork for listing previews, generation and packaging.
package desktopicon

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"os"
)

// placeholderHashes are the known placeholder bytes that must be replaced, not
// kept. Registered in brand-manager's declared-icon-targets placeholder registry.
var placeholderHashes = map[string]bool{
	"80c4d8d2859afab47cd0a5b85f67d02d9fe0247e521cb980a9e462604d006e24": true, // react-vite apple-icon-180
	"d6fc31f168b5e32c1e7117faa208dc451e82a21d3b6fe2f30c45a47bffe8cb2a": true, // react-vite favicon-196
	"3ab1dfe4d938bc2a2c1f3d2b300828ed97c65d1a113128866b743b97aff2f654": true, // react-vite manifest-icon-192.maskable
	"7e41bbd6f20456270710e878b88cedae4175465dd28adad0905dc2d8c5f24796": true, // react-vite manifest-icon-512.maskable
	"75ccd7d14e470b80a07986ee693ba755aff663d9cb346aa7c492d04d3e8c8f78": true, // desktop 256x256 placeholder (663 B)
	"93d376406bbc46cab650351a81b16d8b4a36adc9979b299c27413d5527c0dc7d": true, // desktop 512x512 placeholder (1817 B)
	"8afc9cb0e46be8347433188dcacedbc95b8424a0f3e21a837d120dc47f2a4f59": true, // desktop 16x16 placeholder
	"c8734c930135bfe23762c4f2c211d55c40de38ae7e7880cb041f969e8bf3aa6b": true, // desktop 32x32 placeholder
	"05c38a2deadb0a6fd54a3dcfd747898aac4da476288aae1d2da06c4573537465": true, // desktop 48x48 placeholder
	"ab53df3db0985319918519cb37e3ceea5a86ba969a08442cbfa4f0f6d6eca038": true, // desktop 128x128 placeholder
	"d5980c80fb6855432d115ade65585585ece71982608d1b77351b11fbe749052b": true, // desktop 1024x1024 placeholder
	"6ec56d91b27232305c9271800b7f36af478b08a3bdcccbb11b0fbc0ed85f1fde": true, // react-vite apple-touch-icon.png
	"182f80d2cc53eda7d4eb1afa6ca43da802a127793140656b59163aabca42f081": true, // react-vite favicon-16.png
	"bea3831ffad435516291003e907a6160e5834b75f7ac625eadd99f091b839e09": true, // react-vite favicon-196.png
	"4233184e0cad164596484b95c2d199ce3ce17e589d48a66a8b8a2d64b072305f": true, // react-vite favicon-32.png
	"8a251d975c3484cfc7d6eebb35b2e28360f6f4cdcf18502d2f642b73aad7b602": true, // react-vite icon-192.png
	"2970439bc43d56cd8ded8d2375dbe03c25d7d57d76fc0d4f5b72de9e3806fbaa": true, // react-vite icon-512.png
	"a3cdc03013621d05ec5e42aba24235ae452fd785f0adae153523386dee396255": true, // react-vite og-image.png
	"9e45b711f2317d1930df7595c9d49d437c81ac185aa9fff20738804eb9b8417b": true, // react-vite logo.svg
}

// Read rejects stock templates, malformed PNGs and single-color tiles.
// Premultiplied channels ignore hidden RGB in transparent pixels while
// retaining alpha differences for monochrome silhouettes.
func Read(path string, size int) (image.Image, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Decode(data, path, size)
}

// Decode checks bytes already read through a confined app root. A size of
// zero permits a square source that the generator will resize.
func Decode(data []byte, path string, size int) (image.Image, error) {
	sum := sha256.Sum256(data)
	if placeholderHashes[hex.EncodeToString(sum[:])] {
		return nil, fmt.Errorf("placeholder icon %s", path)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != cfg.Height || cfg.Width > 4096 || (size > 0 && cfg.Width != size) {
		return nil, fmt.Errorf("invalid desktop icon %s: expected square PNG up to 4096 pixels matching the target size", path)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode icon %s: %w", path, err)
	}
	r, g, b, a := img.At(0, 0).RGBA()
	for y := 0; y < cfg.Height; y++ {
		for x := 0; x < cfg.Width; x++ {
			rr, gg, bb, aa := img.At(x, y).RGBA()
			if r != rr || g != gg || b != bb || a != aa {
				return img, nil
			}
		}
	}
	return nil, fmt.Errorf("flat desktop icon %s: apply Brand Manager electron-v1 artwork", path)
}
