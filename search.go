package main

import (
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
)

const maxSearchDays = 30
const filterSubject = "网上购票系统"
const folder = "其他文件夹/邮件转移"

var china = time.FixedZone("CST", 8*3600)

func search(cfg searchConfig) ([]string, error) {
	if cfg.Days < 1 {
		return nil, fmt.Errorf("days must be positive")
	}
	c, err := client.DialTLS("imap.exmail.qq.com:993", nil)
	if err != nil {
		return nil, fmt.Errorf("dial IMAP: %w", err)
	}
	c.Timeout = 45 * time.Second
	defer c.Logout()
	if err = c.Login(cfg.Username, cfg.Password); err != nil {
		return nil, fmt.Errorf("login: %w", err)
	}
	box, err := c.Select(folder, true)
	if err != nil {
		return nil, fmt.Errorf("select folder: %w", err)
	}
	return readMailbox(c, box, cfg, time.Now())
}

type mailbox interface {
	UidSearch(*imap.SearchCriteria) ([]uint32, error)
	UidFetch(*imap.SeqSet, []imap.FetchItem, chan *imap.Message) error
}

// IMAP BEFORE 不含截止日。今天计作第一天，所有分段均为左闭右开。
func readMailbox(c mailbox, box *imap.MailboxStatus, cfg searchConfig, now time.Time) ([]string, error) {
	y, m, d := now.In(china).Date()
	end := time.Date(y, m, d+1, 0, 0, 0, 0, china)
	seen := map[uint32]bool{}
	var matched []uint32
	subject := subjectSection()
	for left := cfg.Days; left > 0; {
		n := min(left, maxSearchDays)
		start := end.AddDate(0, 0, -n)
		filter := imap.NewSearchCriteria()
		filter.Since, filter.Before = start, end
		var ids []uint32
		var err error
		for attempt := 0; attempt < 3; attempt++ {
			ids, err = c.UidSearch(filter)
			if err == nil {
				break
			}
		}
		if err != nil {
			return nil, fmt.Errorf("search %s: %w", start.Format(time.DateOnly), err)
		}
		var fresh []uint32
		for _, id := range ids {
			if id != 0 && !seen[id] {
				seen[id] = true
				fresh = append(fresh, id)
			}
		}
		for batch := range slices.Chunk(fresh, 200) {
			err = fetch(c, batch, subject.FetchItem(), func(msg *imap.Message) error {
				r := msg.GetBody(subject)
				if r == nil {
					return fmt.Errorf("missing subject header")
				}
				header, err := mail.ReadMessage(r)
				if err != nil {
					return err
				}
				if strings.Contains(decodeSubject(header.Header.Get("Subject")), filterSubject) {
					matched = append(matched, msg.Uid)
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
		end = start
		left -= n
	}
	var mails []string
	cache := mailCache(cfg.Username, box.UidValidity)
	var missing []uint32
	for _, id := range matched {
		if b, ok := cache.load(id); ok {
			texts, err := mailTexts(b)
			if err == nil {
				mails = append(mails, texts...)
				continue
			}
		}
		missing = append(missing, id)
	}
	section := &imap.BodySectionName{Peek: true}
	for batch := range slices.Chunk(missing, 30) {
		err := fetch(c, batch, section.FetchItem(), func(msg *imap.Message) error {
			r := msg.GetBody(section)
			if r == nil {
				return fmt.Errorf("missing body")
			}
			b, err := readSource(r)
			if err != nil {
				return err
			}
			texts, err := mailTexts(b)
			if err != nil {
				return err
			}
			cache.save(msg.Uid, b)
			mails = append(mails, texts...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return mails, nil
}

// 每次都读完通道并检查命令结果，只重试未收到的 UID。
func fetch(c mailbox, ids []uint32, item imap.FetchItem, consume func(*imap.Message) error) error {
	pending := map[uint32]bool{}
	for _, id := range ids {
		pending[id] = true
	}
	var last error
	for attempt := 0; attempt < 3 && len(pending) > 0; attempt++ {
		set := new(imap.SeqSet)
		for id := range pending {
			set.AddNum(id)
		}
		ch := make(chan *imap.Message, 10)
		done := make(chan error, 1)
		go func() { done <- c.UidFetch(set, []imap.FetchItem{imap.FetchUid, item}, ch) }()
		for msg := range ch {
			if msg == nil || !pending[msg.Uid] {
				continue
			}
			if err := consume(msg); err != nil {
				last = fmt.Errorf("UID %d: %w", msg.Uid, err)
				continue
			}
			delete(pending, msg.Uid)
		}
		if err := <-done; err != nil {
			if len(pending) == 0 {
				return fmt.Errorf("IMAP FETCH: %w", err)
			}
			last = err
		}
	}
	if len(pending) > 0 {
		if last == nil {
			last = fmt.Errorf("server omitted messages")
		}
		return fmt.Errorf("IMAP FETCH missing %d UID(s): %w", len(pending), last)
	}
	return nil
}

// 只读取主题，避免其他地址字段格式异常导致整条 ENVELOPE 无法解析。
func subjectSection() *imap.BodySectionName {
	return &imap.BodySectionName{Peek: true, BodyPartName: imap.BodyPartName{Specifier: imap.HeaderSpecifier, Fields: []string{"Subject"}}}
}
