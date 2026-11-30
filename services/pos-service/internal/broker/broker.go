// Package broker abstracts event fan-out behind one interface with two
// production-selectable modes: Upstash QStash (serverless) and local
// (RabbitMQ fanout exchange with HTTP fan-out fallback).
package broker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	amqp "github.com/rabbitmq/amqp091-go"
)

const TransactionExchange = "kasa.transactions"

type Event struct {
	EventID    string          `json:"event_id"`
	TraceID    string          `json:"trace_id"`
	EventType  string          `json:"event_type"`
	OccurredAt string          `json:"occurred_at"`
	OutletID   string          `json:"outlet_id"`
	Payload    json.RawMessage `json:"payload"`
}

type Publisher interface {
	Publish(ctx context.Context, evt Event) error
	Mode() string
	Close() error
}

type Options struct {
	Mode           string
	QStashURLGroup string
	QStashToken    string
	AMQPURL        string
	ConsumerURLs   []string
	InternalSecret string
	Logger         *slog.Logger
}

func NewPublisher(opts Options) Publisher {
	if strings.EqualFold(opts.Mode, "qstash") {
		return &qstashPublisher{
			urlGroup: strings.TrimRight(opts.QStashURLGroup, "/"),
			token:    opts.QStashToken,
			client:   &http.Client{Timeout: 8 * time.Second},
		}
	}
	return &localPublisher{
		amqpURL:   opts.AMQPURL,
		consumers: opts.ConsumerURLs,
		secret:    opts.InternalSecret,
		client:    &http.Client{Timeout: 8 * time.Second},
		log:       opts.Logger,
	}
}

type qstashPublisher struct {
	urlGroup string
	token    string
	client   *http.Client
}

func (p *qstashPublisher) Mode() string { return "qstash" }
func (p *qstashPublisher) Close() error { return nil }

func (p *qstashPublisher) Publish(ctx context.Context, evt Event) error {
	if p.urlGroup == "" {
		return errors.New("qstash: QSTASH_URL_GROUP is not configured")
	}
	body, err := json.Marshal(evt)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.urlGroup, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Upstash-Method", http.MethodPost)
	req.Header.Set("Upstash-Retries", "3")
	req.Header.Set("Upstash-Forward-Content-Type", "application/json")
	req.Header.Set("Upstash-Deduplication-Id", evt.EventID)
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("qstash publish: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("qstash publish status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

type localPublisher struct {
	amqpURL   string
	consumers []string
	secret    string
	client    *http.Client
	log       *slog.Logger

	mu   sync.Mutex
	conn *amqp.Connection
	ch   *amqp.Channel
}

func (p *localPublisher) Mode() string { return "local" }

func (p *localPublisher) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ch != nil {
		_ = p.ch.Close()
	}
	if p.conn != nil {
		return p.conn.Close()
	}
	return nil
}

func (p *localPublisher) channel() (*amqp.Channel, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ch != nil && p.conn != nil && !p.conn.IsClosed() {
		return p.ch, nil
	}
	conn, err := amqp.Dial(p.amqpURL)
	if err != nil {
		return nil, err
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := ch.ExchangeDeclare(TransactionExchange, "fanout", true, false, false, false, nil); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, err
	}
	p.conn, p.ch = conn, ch
	return ch, nil
}

func (p *localPublisher) Publish(ctx context.Context, evt Event) error {
	body, err := json.Marshal(evt)
	if err != nil {
		return err
	}
	if p.amqpURL != "" {
		if ch, err := p.channel(); err == nil {
			pubCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			err = ch.PublishWithContext(pubCtx, TransactionExchange, "", false, false, amqp.Publishing{
				ContentType:  "application/json",
				DeliveryMode: amqp.Persistent,
				MessageId:    evt.EventID,
				Timestamp:    time.Now(),
				Body:         body,
			})
			if err == nil {
				return nil
			}
			p.mu.Lock()
			if p.ch != nil {
				_ = p.ch.Close()
			}
			if p.conn != nil {
				_ = p.conn.Close()
			}
			p.ch, p.conn = nil, nil
			p.mu.Unlock()
			if p.log != nil {
				p.log.Warn("amqp_publish_failed_falling_back_to_http", "error", err)
			}
		}
	}
	return p.publishHTTP(ctx, body, evt)
}

func (p *localPublisher) publishHTTP(ctx context.Context, body []byte, evt Event) error {
	if len(p.consumers) == 0 {
		return errors.New("local broker: no consumer URLs configured")
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(p.consumers))
	for _, base := range p.consumers {
		wg.Add(1)
		go func(base string) {
			defer wg.Done()
			url := strings.TrimRight(base, "/") + "/api/v1/events"
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
			if err != nil {
				errs <- err
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Internal-Secret", p.secret)
			req.Header.Set("X-Trace-Id", evt.TraceID)
			resp, err := p.client.Do(req)
			if err != nil {
				errs <- fmt.Errorf("%s: %w", url, err)
				return
			}
			defer resp.Body.Close()
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			if resp.StatusCode >= 300 {
				errs <- fmt.Errorf("%s: status %d", url, resp.StatusCode)
			}
		}(base)
	}
	wg.Wait()
	close(errs)
	var messages []string
	for err := range errs {
		messages = append(messages, err.Error())
	}
	if len(messages) > 0 {
		return errors.New("local fanout: " + strings.Join(messages, "; "))
	}
	return nil
}

// VerifyQStashSignature validates the Upstash-Signature JWT (HS256) against the
// current and next signing keys and binds it to the raw request body hash.
func VerifyQStashSignature(rawBody []byte, signature, currentKey, nextKey string) error {
	if signature == "" {
		return errors.New("missing signature")
	}
	keys := make([]string, 0, 2)
	for _, k := range []string{currentKey, nextKey} {
		if k != "" {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return errors.New("no qstash signing keys configured")
	}
	sum := sha256.Sum256(rawBody)
	expected := base64.RawURLEncoding.EncodeToString(sum[:])

	for _, key := range keys {
		claims := jwt.MapClaims{}
		token, err := jwt.ParseWithClaims(signature, claims, func(t *jwt.Token) (any, error) {
			return []byte(key), nil
		}, jwt.WithValidMethods([]string{"HS256"}))
		if err != nil || !token.Valid {
			continue
		}
		bodyHash, _ := claims["body"].(string)
		if subtle.ConstantTimeCompare([]byte(bodyHash), []byte(expected)) != 1 {
			continue
		}
		if iss, _ := claims["iss"].(string); iss != "" && iss != "Upstash" {
			continue
		}
		return nil
	}
	return errors.New("invalid qstash signature")
}
