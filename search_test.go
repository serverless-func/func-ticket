package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"testing"
)

func Test_decodeSubject(t *testing.T) {
	ds, err := base64.StdEncoding.DecodeString("5L2g55qE6K6i6ZiF57ut5pyf")
	if err != nil {
		t.Error(err)
	}
	t.Log(string(ds))
}

func Test_search(t *testing.T) {
	if os.Getenv("RUN_MAIL_TESTS") != "1" {
		t.Skip("set RUN_MAIL_TESTS=1 for live IMAP tests")
	}
	cfg := searchConfig{
		Days:     365,
		Password: os.Getenv("MAIL_PWD"),
		Username: os.Getenv("MAIL_USER"),
	}
	mails, err := search(cfg)
	if err != nil {
		t.Error(err)
	}
	for _, m := range mails {
		fmt.Println(m)
	}
}
