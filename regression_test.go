package main

import (
	"encoding/base64"
	"errors"
	"github.com/emersion/go-imap"
	"reflect"
	"strings"
	"testing"
	"time"
)

type fakeMailbox struct {
	windows [][2]string
	fetches int
	fail    bool
}

func (f *fakeMailbox) UidSearch(q *imap.SearchCriteria) ([]uint32, error) {
	f.windows = append(f.windows, [2]string{q.Since.Format(time.DateOnly), q.Before.Format(time.DateOnly)})
	return []uint32{1, 2, 1}, nil
}
func (f *fakeMailbox) UidFetch(s *imap.SeqSet, _ []imap.FetchItem, ch chan *imap.Message) error {
	defer close(ch)
	f.fetches++
	if f.fail {
		return errors.New("fetch failure")
	}
	if s.Contains(1) {
		ch <- &imap.Message{Uid: 1, Body: map[*imap.BodySectionName]imap.Literal{subjectSection(): strings.NewReader("Subject: other\r\n\r\n")}}
	}
	if f.fetches > 1 && s.Contains(2) {
		ch <- &imap.Message{Uid: 2, Body: map[*imap.BodySectionName]imap.Literal{subjectSection(): strings.NewReader("Subject: other\r\n\r\n")}}
	}
	return nil
}
func TestDatesAndRetry(t *testing.T) {
	f := new(fakeMailbox)
	now := time.Date(2026, 12, 13, 17, 0, 0, 0, time.UTC)
	_, err := readMailbox(f, &imap.MailboxStatus{}, searchConfig{Days: 31}, now)
	want := [][2]string{{"2026-11-15", "2026-12-15"}, {"2026-11-14", "2026-11-15"}}
	if err != nil || !reflect.DeepEqual(f.windows, want) || f.fetches != 2 {
		t.Fatal(err, f)
	}
	f = &fakeMailbox{fail: true}
	_, err = readMailbox(f, &imap.MailboxStatus{}, searchConfig{Days: 1}, now)
	if err == nil || f.fetches != 3 || f.windows[0][0] != "2026-12-14" {
		t.Fatal(err, f)
	}
}
func TestMailParts(t *testing.T) {
	html := base64.StdEncoding.EncodeToString([]byte("<b>订单号码</b> EB123"))
	raw := "Content-Type: multipart/mixed; boundary=x\r\n\r\n" +
		"--x\r\nContent-Disposition: attachment\r\nContent-Type: application/pdf\r\n\r\nignore\r\n" +
		"--x\r\nContent-Type: multipart/alternative; boundary=y\r\n\r\n" +
		"--y\r\nContent-Type: TEXT/HTML; charset=\"UTF-8\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" + html + "\r\n--y--\r\n--x--\r\n"
	texts, err := mailTexts([]byte(raw))
	if err != nil || !reflect.DeepEqual(texts, []string{"订单号码EB123"}) {
		t.Fatal(texts, err)
	}
}
func TestTicketIdentity(t *testing.T) {
	trip := "，2026年12月14日08:00开，甲站-乙站，G1次列车，1车1号，二等座，票价10.0元"
	buy := "订单号码EB123，成功购买1.张三" + trip
	fee := "，退票费1.0元，应退票款9.0元"
	refund := "订单号码EB123，退票业务：张三" + trip + fee + "：李四" + trip + fee
	rows := collectTickets([]string{buy, buy, refund, refund})
	if len(rows) != 3 || rows[0].IsRefund || !rows[1].IsRefund || rows[2].Name != "李四" {
		t.Fatal(rows)
	}
}
func TestCacheScope(t *testing.T) {
	t.Setenv("TICKET_CACHE_DIR", t.TempDir())
	cache := mailCache("a", 1)
	cache.save(1, []byte("test"))
	if b, ok := cache.load(1); !ok || string(b) != "test" {
		t.Fatal("cache miss")
	}
	for _, other := range []cacheDir{mailCache("a", 2), mailCache("b", 1), mailCache("a", 0)} {
		if _, ok := other.load(1); ok {
			t.Fatal("cache scope")
		}
	}
}
