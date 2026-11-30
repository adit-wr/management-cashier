// Package broker holds the shared event envelope, QStash signature
// verification and the local RabbitMQ consumer used outside Vercel.
package broker

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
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

func ParseEvent(raw []byte) (Event, error) {
	var evt Event
	if err := json.Unmarshal(raw, &evt); err != nil {
		return Event{}, fmt.Errorf("decode event: %w", err)
	}
	if _, err := uuid.Parse(evt.EventID); err != nil {
		return Event{}, errors.New("event_id must be a uuid")
	}
	if _, err := uuid.Parse(evt.TraceID); err != nil {
		return Event{}, errors.New("trace_id must be a uuid")
	}
	if evt.EventType == "" {
		return Event{}, errors.New("event_type is required")
	}
	if len(evt.Payload) == 0 || string(evt.Payload) == "null" {
		return Event{}, errors.New("payload is required")
	}
	return evt, nil
}

// VerifyQStashSignature validates the Upstash-Signature JWT against the current
// and next signing keys, binding it to the raw body hash.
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

// RunAMQPConsumer blocks forever, consuming the fanout exchange into a durable
// per-service queue. It is only started by cmd/server in local mode.
func RunAMQPConsumer(amqpURL, queue string, handler func(context.Context, Event) error, log *slog.Logger) {
	for {
		if err := consumeOnce(amqpURL, queue, handler, log); err != nil {
			log.Warn("amqp_consumer_retry", "queue", queue, "error", err)
			time.Sleep(3 * time.Second)
		}
	}
}

func consumeOnce(amqpURL, queue string, handler func(context.Context, Event) error, log *slog.Logger) error {
	conn, err := amqp.Dial(amqpURL)
	if err != nil {
		return err
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	defer ch.Close()
	if err := ch.ExchangeDeclare(TransactionExchange, "fanout", true, false, false, false, nil); err != nil {
		return err
	}
	q, err := ch.QueueDeclare(queue, true, false, false, false, nil)
	if err != nil {
		return err
	}
	if err := ch.QueueBind(q.Name, "", TransactionExchange, false, nil); err != nil {
		return err
	}
	msgs, err := ch.Consume(q.Name, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	log.Info("amqp_consumer_started", "queue", queue)
	for d := range msgs {
		evt, err := ParseEvent(d.Body)
		if err != nil {
			log.Warn("amqp_bad_event", "error", err)
			_ = d.Nack(false, false)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err = handler(ctx, evt)
		cancel()
		if err != nil {
			log.Warn("amqp_event_failed", "event_id", evt.EventID, "error", err)
			_ = d.Nack(false, false)
			continue
		}
		_ = d.Ack(false)
	}
	return errors.New("amqp consumer channel closed")
}
