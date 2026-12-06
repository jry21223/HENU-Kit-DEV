package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	notice "henukit.dev/notice"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	pool, err := pgxpool.New(ctx, os.Getenv("NOTICE_DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	sender := notice.ChannelWebhookSender{
		WebhookSender: notice.WebhookSender{
			URL:    os.Getenv("NOTICE_DELIVERY_URL"),
			Token:  os.Getenv("NOTICE_DELIVERY_TOKEN"),
			Client: &http.Client{Timeout: deliveryTimeout(os.Getenv("NOTICE_DELIVERY_TIMEOUT_SECONDS"))},
		},
		QQURL:   os.Getenv("NOTICE_QQ_DELIVERY_URL"),
		QQToken: os.Getenv("NOTICE_QQ_DELIVERY_TOKEN"),
	}
	worker, err := notice.NewWorker(pool, sender)
	if err != nil {
		log.Fatal(err)
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		processed, runErr := worker.RunOnce(ctx)
		if runErr != nil {
			log.Printf("Notice delivery attempt: %v", runErr)
		}
		if processed {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func deliveryTimeout(value string) time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return notice.DefaultDeliveryTimeout
	}
	return time.Duration(max(5, min(60, seconds))) * time.Second
}
