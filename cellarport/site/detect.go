package site

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/simonwistow/decant/codec"
)

// MaxHeader is the most of each file /detect accepts. The page sends only
// a file's first line, which is all detection reads, so a client sending
// more is either broken or not the page.
const MaxHeader = 16 << 10

// detectRequest is what the page's script sends when files are chosen:
// each file's name and its first line, raw bytes (base64 in JSON), so that
// UTF-16 and Windows-1252 headers arrive exactly as they are on disk.
type detectRequest struct {
	Files []struct {
		Name string `json:"name"`
		Head []byte `json:"head"`
	} `json:"files"`
}

type detectFile struct {
	Name string `json:"name"`
	Kind string `json:"kind,omitempty"` // "past bottles"
}

type detectResponse struct {
	Codec string       `json:"codec,omitempty"` // "invintory"
	Label string       `json:"label,omitempty"` // "InVintory"
	Files []detectFile `json:"files,omitempty"`
	Error string       `json:"error,omitempty"`
}

// detect identifies the app that produced some files from their header
// lines alone. Nothing but headers reaches it, and nothing is kept.
func (s *server) detect(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, int64(MaxFiles*MaxHeader*2)) // base64 and JSON overhead
	var req detectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, detectResponse{Error: "Couldn't read the request."})
		return
	}
	if len(req.Files) == 0 || len(req.Files) > MaxFiles {
		writeJSON(w, http.StatusBadRequest, detectResponse{Error: "Choose between 1 and 20 files."})
		return
	}
	files := make([]codec.File, len(req.Files))
	for i, f := range req.Files {
		if len(f.Head) > MaxHeader {
			writeJSON(w, http.StatusRequestEntityTooLarge, detectResponse{Error: "Send only each file's first line."})
			return
		}
		files[i] = codec.File{Name: cleanName(f.Name, i), Data: f.Head}
	}
	c, matches, err := codec.Resolve(files)
	if err != nil {
		msg := "Those files don't look like an export cellarport knows."
		if errors.Is(err, codec.ErrUndetected) {
			// Not capitalised: the message often starts with a file name.
			msg = strings.TrimPrefix(err.Error(), "codec: can't tell which format these files are: ") + "."
		}
		writeJSON(w, http.StatusOK, detectResponse{Error: msg})
		return
	}
	res := detectResponse{Codec: c.Name(), Label: label(c.Name())}
	for _, m := range matches {
		res.Files = append(res.Files, detectFile{Name: m.File, Kind: strings.ReplaceAll(m.Kind, "-", " ")})
	}
	writeJSON(w, http.StatusOK, res)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the status is sent; a failed write means the client left
}
