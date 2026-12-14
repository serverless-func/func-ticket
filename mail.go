package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"os"
	"path/filepath"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html/charset"
)

// 仅在显式指定本地目录时缓存，按账号、文件夹和 UIDVALIDITY 隔离。
type cacheDir string

func mailCache(user string, validity uint32) cacheDir {
	root := os.Getenv("TICKET_CACHE_DIR")
	if root == "" || validity == 0 {
		return ""
	}
	digest := sha256.Sum256([]byte(fmt.Sprint(user, folder, validity)))
	return cacheDir(filepath.Join(root, fmt.Sprintf("%x", digest[:8])))
}
func (d cacheDir) path(id uint32) string { return filepath.Join(string(d), fmt.Sprintf("%d.eml", id)) }
func (d cacheDir) load(id uint32) ([]byte, bool) {
	if d == "" {
		return nil, false
	}
	b, err := os.ReadFile(d.path(id))
	return b, err == nil && len(b) > 0
}
func (d cacheDir) save(id uint32, b []byte) {
	if d == "" || os.MkdirAll(string(d), 0700) != nil {
		return
	}
	f, err := os.CreateTemp(string(d), "mail-*")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if f.Close() == nil && err == nil {
		_ = os.Rename(f.Name(), d.path(id))
	}
}
func decodeSubject(s string) string {
	dec := mime.WordDecoder{CharsetReader: charset.NewReaderLabel}
	if v, err := dec.DecodeHeader(s); err == nil {
		return v
	}
	return s
}
func readSource(r io.Reader) ([]byte, error) {
	const limit = 32 << 20
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if len(b) > limit {
		return nil, fmt.Errorf("email exceeds 32 MiB")
	}
	return b, err
}
func mailTexts(raw []byte) ([]string, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	return readPart(msg.Header, msg.Body, 0)
}
func readPart(h mail.Header, r io.Reader, depth int) ([]string, error) {
	if depth > 16 {
		return nil, fmt.Errorf("MIME nesting limit reached")
	}
	disp, dp, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
	if disp == "attachment" || dp["filename"] != "" {
		return nil, nil
	}
	ct := h.Get("Content-Type")
	if ct == "" {
		ct = "text/plain"
	}
	kind, params, err := mime.ParseMediaType(ct)
	if err != nil {
		return nil, err
	}
	if params["name"] != "" {
		return nil, nil
	}
	if strings.HasPrefix(kind, "multipart/") {
		parts := multipart.NewReader(r, params["boundary"])
		var out []string
		for {
			part, err := parts.NextRawPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			texts, err := readPart(mail.Header(part.Header), part, depth+1)
			part.Close()
			if err != nil {
				return nil, err
			}
			out = append(out, texts...)
		}
		return out, nil
	}
	if kind != "text/html" && kind != "text/plain" {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(h.Get("Content-Transfer-Encoding"))) {
	case "base64":
		r = base64.NewDecoder(base64.StdEncoding, r)
	case "quoted-printable":
		r = quotedprintable.NewReader(r)
	}
	if label := params["charset"]; label != "" && !strings.EqualFold(label, "utf-8") {
		r, err = charset.NewReaderLabel(label, r)
		if err != nil {
			return nil, err
		}
	}
	var text string
	if kind == "text/html" {
		doc, err := goquery.NewDocumentFromReader(r)
		if err != nil {
			return nil, err
		}
		text = doc.Text()
	} else {
		b, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		text = string(b)
	}
	return []string{strings.Join(strings.Fields(text), "")}, nil
}
