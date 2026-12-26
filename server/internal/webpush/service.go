// Package webpush provides VAPID key management and Web Push delivery.
package webpush

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	webpushlib "github.com/SherClockHolmes/webpush-go"
	"github.com/lx-wnk/kontor/server/internal/db/rawrepo"
)

const (
	keyVAPIDPublic  = "vapid_public_key"
	keyVAPIDPrivate = "vapid_private_key"
	keyVAPIDSubject = "vapid_subject"
)

const (
	// ttlSeconds is how long the push service keeps a message for a device that
	// is asleep or offline, which is the usual state when the user is away.
	ttlSeconds  = 3600
	sendTimeout = 10 * time.Second
)

// ErrNoSubscription means no browser is registered.
var ErrNoSubscription = errors.New("no browser is registered for notifications")

// sendNotification is a package-level var so tests can override the real HTTP call.
var sendNotification = webpushlib.SendNotificationWithContext

// Service manages VAPID keys and push subscription delivery.
type Service struct {
	cfgRepo rawrepo.NotificationConfigRepo
	subRepo rawrepo.PushSubscriptionRepo
	// OnChange, when set, runs after a subscription was added or removed.
	OnChange func()
}

// NewService returns a Service backed by the given repos.
func NewService(cfgRepo rawrepo.NotificationConfigRepo, subRepo rawrepo.PushSubscriptionRepo) *Service {
	return &Service{cfgRepo: cfgRepo, subRepo: subRepo}
}

// GenerateVAPIDKeys generates and persists VAPID keys if not already present.
// Idempotent — returns existing public key if already generated.
// Returns (publicKey, alreadyExisted, error).
func (s *Service) GenerateVAPIDKeys(ctx context.Context, subject string) (publicKey string, alreadyExisted bool, err error) {
	existing, found, err := s.cfgRepo.Get(ctx, keyVAPIDPublic)
	if err != nil {
		return "", false, fmt.Errorf("webpush.GenerateVAPIDKeys: check existing: %w", err)
	}
	if found {
		return existing, true, nil
	}

	if subject == "" {
		// PWA-09: VAPID subject must be a mailto: address or an https: URL.
		// To use https: form, pass e.g. "https://yourdomain.example.com" as the subject parameter.
		subject = "mailto:admin@localhost"
	}

	privKey, pubKey, err := webpushlib.GenerateVAPIDKeys()
	if err != nil {
		return "", false, fmt.Errorf("webpush.GenerateVAPIDKeys: generate: %w", err)
	}

	if err := s.cfgRepo.Set(ctx, keyVAPIDPrivate, privKey); err != nil {
		return "", false, fmt.Errorf("webpush.GenerateVAPIDKeys: persist private: %w", err)
	}
	if err := s.cfgRepo.Set(ctx, keyVAPIDPublic, pubKey); err != nil {
		return "", false, fmt.Errorf("webpush.GenerateVAPIDKeys: persist public: %w", err)
	}
	if err := s.cfgRepo.Set(ctx, keyVAPIDSubject, subject); err != nil {
		return "", false, fmt.Errorf("webpush.GenerateVAPIDKeys: persist subject: %w", err)
	}
	return pubKey, false, nil
}

// GetPublicKey returns the current public VAPID key, or ("", false, nil) if not yet generated.
func (s *Service) GetPublicKey(ctx context.Context) (publicKey string, found bool, err error) {
	pub, found, err := s.cfgRepo.Get(ctx, keyVAPIDPublic)
	if err != nil {
		return "", false, fmt.Errorf("webpush.GetPublicKey: %w", err)
	}
	return pub, found, nil
}

// RegisterSubscription stores a browser push subscription (idempotent via INSERT OR IGNORE on endpoint).
func (s *Service) RegisterSubscription(ctx context.Context, sub rawrepo.PushSubscription) error {
	if err := s.subRepo.Register(ctx, sub); err != nil {
		return fmt.Errorf("webpush.RegisterSubscription: %w", err)
	}
	s.changed()
	return nil
}

// RemoveSubscription forgets a browser push subscription; an unknown endpoint is not an error.
func (s *Service) RemoveSubscription(ctx context.Context, endpoint string) error {
	if err := s.subRepo.DeleteByEndpoint(ctx, endpoint); err != nil {
		return fmt.Errorf("webpush.RemoveSubscription: %w", err)
	}
	s.changed()
	return nil
}

// HasSubscriptions reports whether any browser is registered, true when that
// cannot be read: the delivery then fails visibly instead of never being tried.
func (s *Service) HasSubscriptions(ctx context.Context) bool {
	subs, err := s.subRepo.ListAll(ctx)
	if err != nil {
		slog.Warn("webpush: reading the subscriptions failed", "err", err)
	}
	return err != nil || len(subs) > 0
}

func (s *Service) changed() {
	if s.OnChange != nil {
		s.OnChange()
	}
}

// SendToAll sends a push notification payload to all registered subscribers.
// Continues on individual delivery errors (logs them). Returns aggregate error count,
// and ErrNoSubscription when no registered browser is left to reach.
func (s *Service) SendToAll(ctx context.Context, payload []byte) (int, error) {
	pubKey, found, err := s.cfgRepo.Get(ctx, keyVAPIDPublic)
	if err != nil {
		return 0, fmt.Errorf("webpush.SendToAll: load public key: %w", err)
	}
	if !found {
		return 0, fmt.Errorf("webpush.SendToAll: VAPID keys not generated")
	}
	privKey, _, err := s.cfgRepo.Get(ctx, keyVAPIDPrivate)
	if err != nil {
		return 0, fmt.Errorf("webpush.SendToAll: load private key: %w", err)
	}
	subject, _, err := s.cfgRepo.Get(ctx, keyVAPIDSubject)
	if err != nil {
		return 0, fmt.Errorf("webpush.SendToAll: load subject: %w", err)
	}
	if subject == "" {
		subject = "mailto:admin@localhost"
	}

	subs, err := s.subRepo.ListAll(ctx)
	if err != nil {
		return 0, fmt.Errorf("webpush.SendToAll: list subscriptions: %w", err)
	}

	errCount, gone := 0, 0
	client := &http.Client{Timeout: sendTimeout}
	for _, sub := range subs {
		resp, sendErr := sendNotification(ctx, payload, &webpushlib.Subscription{
			Endpoint: sub.Endpoint,
			Keys: webpushlib.Keys{
				P256dh: sub.P256dh,
				Auth:   sub.Auth,
			},
		}, &webpushlib.Options{
			VAPIDPublicKey:  pubKey,
			VAPIDPrivateKey: privKey,
			Subscriber:      subject,
			TTL:             ttlSeconds,
			HTTPClient:      client,
		})
		if sendErr != nil {
			if resp != nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}
			slog.Warn("webpush: delivery failed", "endpoint", sub.Endpoint, "err", sendErr)
			errCount++
			continue
		}
		if resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusNotFound {
			slog.Info("webpush: pruning stale subscription", "endpoint", sub.Endpoint, "status", resp.StatusCode)
			_ = s.subRepo.DeleteByEndpoint(ctx, sub.Endpoint)
			gone++
		} else if resp.StatusCode >= http.StatusBadRequest {
			slog.Warn("webpush: delivery refused", "endpoint", sub.Endpoint, "status", resp.StatusCode)
			errCount++
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}
	if gone > 0 {
		s.changed()
	}
	if gone == len(subs) {
		return 0, ErrNoSubscription
	}
	return errCount, nil
}
