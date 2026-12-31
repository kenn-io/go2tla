package everystate

// Version is the Everystate release go2tla runs.
const Version = "0.4.14"

// archives lists the files of that release on GitHub, by GOOS/GOARCH. Each
// line has all that Renovate changes for a new release, and
//
//	go run ./internal/everystate/pin VERSION
//
// writes them again, with Version and the pin in mise.toml.
var archives = map[string]archive{
	"darwin/amd64":  {"everystate-darwin-x64.tar.gz", "v0.4.14", "856fbb62f983933bd91bedbd42a7e4933b9a8f111352f7fd96e7609579d80981"},
	"darwin/arm64":  {"everystate-darwin-arm64.tar.gz", "v0.4.14", "add05a1632a573fd7b93a1b1e070fc1b9599831146fa3ee2b0ab0a573329d9ff"},
	"linux/amd64":   {"everystate-linux-x64.tar.gz", "v0.4.14", "ea859928a337615de7eb28498c0788bdbe705238134728af9c25c62d435dcb6e"},
	"linux/arm64":   {"everystate-linux-arm64.tar.gz", "v0.4.14", "0cedff4c1bf5a1e8aa1476937c176260637018f1984640fbf2c4fedb18041869"},
	"windows/amd64": {"everystate-win32-x64.tar.gz", "v0.4.14", "9953e9603066e108024988271ee40d3c327479ae1b686d6b0c5daf83c52246d7"},
}

// archive is one file of a release, and the SHA-256 of its bytes.
type archive struct{ name, tag, sha256 string }
