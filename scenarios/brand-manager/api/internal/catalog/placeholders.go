package catalog

// placeholderHashes are known placeholder bytes that must never ship as a real
// icon: the react-vite template PNGs and the scenario-to-desktop 663-byte /
// 1817-byte placeholders.
var placeholderHashes = map[string]string{
	"80c4d8d2859afab47cd0a5b85f67d02d9fe0247e521cb980a9e462604d006e24": "react-vite template apple-icon-180.png",
	"d6fc31f168b5e32c1e7117faa208dc451e82a21d3b6fe2f30c45a47bffe8cb2a": "react-vite template favicon-196.png",
	"3ab1dfe4d938bc2a2c1f3d2b300828ed97c65d1a113128866b743b97aff2f654": "react-vite template manifest-icon-192.maskable.png",
	"7e41bbd6f20456270710e878b88cedae4175465dd28adad0905dc2d8c5f24796": "react-vite template manifest-icon-512.maskable.png",
	"75ccd7d14e470b80a07986ee693ba755aff663d9cb346aa7c492d04d3e8c8f78": "scenario-to-desktop 663-byte placeholder",
	"93d376406bbc46cab650351a81b16d8b4a36adc9979b299c27413d5527c0dc7d": "scenario-to-desktop 1817-byte placeholder",
	// scenario-to-desktop's exact-size grey placeholders (icon-<size>x<size>.png)
	// for the sizes its generator emits. The 256 and 512 values above are the
	// same bytes, retained with their historical origin labels.
	"8afc9cb0e46be8347433188dcacedbc95b8424a0f3e21a837d120dc47f2a4f59": "scenario-to-desktop 16x16 placeholder",
	"c8734c930135bfe23762c4f2c211d55c40de38ae7e7880cb041f969e8bf3aa6b": "scenario-to-desktop 32x32 placeholder",
	"05c38a2deadb0a6fd54a3dcfd747898aac4da476288aae1d2da06c4573537465": "scenario-to-desktop 48x48 placeholder",
	"ab53df3db0985319918519cb37e3ceea5a86ba969a08442cbfa4f0f6d6eca038": "scenario-to-desktop 128x128 placeholder",
	"d5980c80fb6855432d115ade65585585ece71982608d1b77351b11fbe749052b": "scenario-to-desktop 1024x1024 placeholder",
	// react-vite template placeholders under the /public/* layout (the template
	// now ships web-public-v1 names; the 4 entries above are the legacy
	// root-layout bytes still present in unmigrated fleet scenarios).
	"6ec56d91b27232305c9271800b7f36af478b08a3bdcccbb11b0fbc0ed85f1fde": "react-vite template apple-touch-icon.png",
	"182f80d2cc53eda7d4eb1afa6ca43da802a127793140656b59163aabca42f081": "react-vite template favicon-16.png",
	"bea3831ffad435516291003e907a6160e5834b75f7ac625eadd99f091b839e09": "react-vite template favicon-196.png",
	"4233184e0cad164596484b95c2d199ce3ce17e589d48a66a8b8a2d64b072305f": "react-vite template favicon-32.png",
	"8a251d975c3484cfc7d6eebb35b2e28360f6f4cdcf18502d2f642b73aad7b602": "react-vite template icon-192.png",
	"2970439bc43d56cd8ded8d2375dbe03c25d7d57d76fc0d4f5b72de9e3806fbaa": "react-vite template icon-512.png",
	"a3cdc03013621d05ec5e42aba24235ae452fd785f0adae153523386dee396255": "react-vite template og-image.png",
	"9e45b711f2317d1930df7595c9d49d437c81ac185aa9fff20738804eb9b8417b": "react-vite template logo.svg",
}
