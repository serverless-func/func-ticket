package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

type searchConfig struct {
	Username string `form:"username"`
	Password string `form:"password"`
	Days     int    `form:"days"`
}

type HttpResponse struct {
	Msg       string      `json:"msg"`
	Data      interface{} `json:"data"`
	Timestamp int64       `json:"timestamp"`
}

func main() {
	http.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintf(w, "pong")
	})

	http.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = json.NewEncoder(w).Encode(failed("method not allowed"))
			return
		}
		var cfg searchConfig
		err := json.NewDecoder(r.Body).Decode(&cfg)
		defer func() {
			_ = r.Body.Close()
		}()

		if err != nil {
			w.WriteHeader(http.StatusOK) // 原代码用StatusOK，可根据规范改为400
			_ = json.NewEncoder(w).Encode(failed("missing required body"))
			return
		}

		if cfg.Days == 0 {
			cfg.Days = 30
		}

		mails, err := search(cfg)
		if err != nil {
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(failed(err.Error()))
			return
		}
		tickets := collectTickets(mails)
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(data(tickets))
	})

	port := os.Getenv("FC_SERVER_PORT")
	if port == "" {
		port = "9000"
	}

	log.Println("Listening on :" + port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}

func failed(msg string) HttpResponse {
	return HttpResponse{
		Msg:       msg,
		Timestamp: time.Now().Unix(),
	}
}

func data(data interface{}) HttpResponse {
	return HttpResponse{
		Msg:       "success",
		Data:      data,
		Timestamp: time.Now().Unix(),
	}
}

func collectTickets(mails []string) []Ticket {
	tickets := make([]Ticket, 0)
	seen := make(map[Ticket]bool)
	for _, m := range mails {
		ts, err := parse(m)
		if err != nil {
			continue
		}
		for _, t := range ts {
			if !seen[t] {
				seen[t] = true
				tickets = append(tickets, t)
			}
		}
	}
	slices.SortStableFunc(tickets, func(a, b Ticket) int { return strings.Compare(b.DepartDate+b.DepartTime, a.DepartDate+a.DepartTime) })
	return tickets
}
