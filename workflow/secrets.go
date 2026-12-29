package workflow

import (
	"context"
	"os"
	"strings"

	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// RedactedPlaceholder replaces literal secret values in API responses, debug previews,
// and persisted step variable snapshots.
const RedactedPlaceholder = "••••••••"

// SecretResolver resolves named secrets referenced via {{secret.XXX}} placeholders at runtime.
type SecretResolver interface {
	Resolve(ctx context.Context, name string) (string, bool)
}

// SecretResolverFunc adapts a function into a SecretResolver.
type SecretResolverFunc func(ctx context.Context, name string) (string, bool)

// Resolve implements SecretResolver.
func (f SecretResolverFunc) Resolve(ctx context.Context, name string) (string, bool) {
	if f == nil {
		return "", false
	}
	return f(ctx, name)
}

// MapSecretResolver is a static in-memory SecretResolver backed by a string map.
type MapSecretResolver map[string]string

// Resolve implements SecretResolver.
func (m MapSecretResolver) Resolve(_ context.Context, name string) (string, bool) {
	if m == nil {
		return "", false
	}
	v, ok := m[name]
	return v, ok
}

// EnvSecretResolver returns a SecretResolver that looks up environment variables named prefix+name.
func EnvSecretResolver(prefix string) SecretResolver {
	return SecretResolverFunc(func(_ context.Context, name string) (string, bool) {
		if strings.TrimSpace(name) == "" {
			return "", false
		}
		return os.LookupEnv(prefix + name)
	})
}

type secretResolverCtxKey struct{}

// WithSecretResolver injects a SecretResolver into the Engine for resolving {{secret.XXX}} placeholders.
func WithSecretResolver(resolver SecretResolver) EngineOption {
	return func(e *Engine) {
		if isConcreteNonNil(resolver) {
			e.secretResolver = resolver
		} else {
			e.secretResolver = nil
		}
	}
}

func withSecretResolver(ctx context.Context, resolver SecretResolver) context.Context {
	if !isConcreteNonNil(resolver) {
		return ctx
	}
	return context.WithValue(ctx, secretResolverCtxKey{}, resolver)
}

func withMaskedSecretResolver(ctx context.Context) context.Context {
	if ctx == nil {
		return nil
	}
	if _, ok := SecretResolverFromContext(ctx); !ok {
		return ctx
	}
	masked := SecretResolverFunc(func(_ context.Context, _ string) (string, bool) {
		return RedactedPlaceholder, true
	})
	return context.WithValue(ctx, secretResolverCtxKey{}, masked)
}

// SecretResolverFromContext returns the SecretResolver attached to ctx, if any.
func SecretResolverFromContext(ctx context.Context) (SecretResolver, bool) {
	if ctx == nil {
		return nil, false
	}
	r, ok := ctx.Value(secretResolverCtxKey{}).(SecretResolver)
	return r, ok && isConcreteNonNil(r)
}

// GetSecret resolves a secret by name using the SecretResolver attached to ctx.
func GetSecret(ctx context.Context, name string) (string, bool) {
	r, ok := SecretResolverFromContext(ctx)
	if !ok {
		return "", false
	}
	return r.Resolve(ctx, name)
}

var sensitiveExactKeys = map[string]struct{}{
	"password":          {},
	"passwd":            {},
	"secret":            {},
	"apikey":            {},
	"api_key":           {},
	"api-key":           {},
	"privatekey":        {},
	"private_key":       {},
	"private-key":       {},
	"basic_auth":        {},
	"basicauth":         {},
	"authorization":     {},
	"access_token":      {},
	"accesstoken":       {},
	"refresh_token":     {},
	"refreshtoken":      {},
	"auth_token":        {},
	"authtoken":         {},
	"bearer_token":      {},
	"bearertoken":       {},
	"hec_token":         {},
	"hectoken":          {},
	"client_secret":     {},
	"clientsecret":      {},
	"connectionstring":  {},
	"connection_string": {},
	"dsn":               {},
	"token":             {},
	"auth":              {},
	"smtppassword":      {},
	"cookie":            {},
	"set-cookie":        {},
	"x-api-key":         {},
	"x-auth-token":      {},
}

func isSensitiveKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if lower == "" {
		return false
	}
	if _, ok := sensitiveExactKeys[lower]; ok {
		return true
	}
	switch {
	case strings.HasSuffix(lower, "_password"),
		strings.HasSuffix(lower, "_secret"),
		strings.HasSuffix(lower, "_api_key"),
		strings.HasSuffix(lower, "_apikey"),
		strings.HasSuffix(lower, "_token"),
		strings.HasSuffix(lower, "-password"),
		strings.HasSuffix(lower, "-secret"),
		strings.HasSuffix(lower, "-api-key"),
		strings.HasSuffix(lower, "-token"):
		return true
	}
	return false
}

func isPlaceholderReference(val string) bool {
	return strings.Contains(val, "{{") && strings.Contains(val, "}}")
}

func shouldRedactString(key, val string) bool {
	return isSensitiveKey(key) && strings.TrimSpace(val) != "" && !isPlaceholderReference(val)
}

func redactSensitiveAny(v any) any {
	switch m := v.(type) {
	case entity.Json:
		return RedactSensitiveMap(m)
	case map[string]any:
		out := make(map[string]any, len(m))
		for k, item := range m {
			if s, ok := item.(string); ok && shouldRedactString(k, s) {
				out[k] = RedactedPlaceholder
				continue
			}
			out[k] = redactSensitiveAny(item)
		}
		return out
	case []any:
		out := make([]any, len(m))
		for i, item := range m {
			out[i] = redactSensitiveAny(item)
		}
		return out
	default:
		return deepCloneValue(v)
	}
}

// RedactSensitiveMap returns a deep copy of src with literal secret string values masked
// as RedactedPlaceholder. Template/placeholder references (e.g. "{{secret.api_key}}") are preserved.
func RedactSensitiveMap(src entity.Json) entity.Json {
	if len(src) == 0 {
		return nil
	}
	out := make(entity.Json, len(src))
	for k, v := range src {
		if s, ok := v.(string); ok && shouldRedactString(k, s) {
			out[k] = RedactedPlaceholder
			continue
		}
		out[k] = redactSensitiveAny(v)
	}
	return out
}

func redactConfigTuples(src []entity.Tuple[string, string]) []entity.Tuple[string, string] {
	if len(src) == 0 {
		return append([]entity.Tuple[string, string](nil), src...)
	}
	cp := make([]entity.Tuple[string, string], len(src))
	for i, t := range src {
		if shouldRedactString(t.Key, t.Value) {
			t.Value = RedactedPlaceholder
		}
		cp[i] = t
	}
	return cp
}

func redactSteps(src []model.StepDefinition) []model.StepDefinition {
	if src == nil {
		return nil
	}
	out := make([]model.StepDefinition, len(src))
	for i, s := range src {
		cp := s
		cp.Config = RedactSensitiveMap(s.Config)
		cp.SetContext = deepCloneJsonMap(s.SetContext)
		if s.HttpConfig != nil {
			hc := *s.HttpConfig
			if s.HttpConfig.Headers != nil {
				hc.Headers = make(map[string]string, len(s.HttpConfig.Headers))
				for k, v := range s.HttpConfig.Headers {
					if isSensitiveHTTPHeader(k) && strings.TrimSpace(v) != "" && !isPlaceholderReference(v) {
						hc.Headers[k] = RedactedPlaceholder
					} else {
						hc.Headers[k] = v
					}
				}
			}
			cp.HttpConfig = &hc
		}
		if s.SmtpConfig != nil {
			sc := cloneSmtpConfig(*s.SmtpConfig)
			if strings.TrimSpace(sc.Password) != "" && !isPlaceholderReference(sc.Password) {
				sc.Password = RedactedPlaceholder
			}
			cp.SmtpConfig = &sc
		}
		if s.MessagingConfig != nil {
			mc := cloneMessagingConfig(*s.MessagingConfig)
			for k, v := range mc.Headers {
				if isSensitiveHTTPHeader(k) && strings.TrimSpace(v) != "" && !isPlaceholderReference(v) {
					mc.Headers[k] = RedactedPlaceholder
				}
			}
			cp.MessagingConfig = &mc
		}
		if s.DbConfig != nil {
			dc := cloneDbConfig(*s.DbConfig)
			cp.DbConfig = &dc
		}
		if s.CacheConfig != nil {
			cc := *s.CacheConfig
			cp.CacheConfig = &cc
		}
		if s.AiConfig != nil {
			ac := *s.AiConfig
			if strings.TrimSpace(ac.ApiKey) != "" && !isPlaceholderReference(ac.ApiKey) {
				ac.ApiKey = RedactedPlaceholder
			}
			cp.AiConfig = &ac
		}
		out[i] = cp
	}
	return out
}

// RedactDefinitionSecrets returns a deep copy of def with literal secret values masked
// in workflow Config tuples, step Config maps, sensitive HTTP/messaging headers,
// SMTP passwords, and AI API keys.
func RedactDefinitionSecrets(def *model.WorkflowDefinition) *model.WorkflowDefinition {
	if def == nil {
		return nil
	}
	cp := *def
	cp.Props = deepCloneJsonMap(def.Props)
	cp.Config = redactConfigTuples(def.Config)
	cp.Context = deepCloneJsonMap(def.Context)
	cp.Steps = redactSteps(def.Steps)
	cp.Transitions = append([]model.Transition(nil), def.Transitions...)
	return &cp
}

// RedactTemplateSecrets returns a deep copy of tmpl with literal secret values masked.
func RedactTemplateSecrets(tmpl *model.WorkflowTemplate) *model.WorkflowTemplate {
	if tmpl == nil {
		return nil
	}
	cp := *tmpl
	cp.Props = deepCloneJsonMap(tmpl.Props)
	cp.Config = redactConfigTuples(tmpl.Config)
	cp.Context = deepCloneJsonMap(tmpl.Context)
	cp.Steps = redactSteps(tmpl.Steps)
	cp.Transitions = append([]model.Transition(nil), tmpl.Transitions...)
	return &cp
}

func restoreConfigTuples(incoming, existing []entity.Tuple[string, string]) {
	if len(incoming) == 0 || len(existing) == 0 {
		return
	}
	oldByKey := make(map[string]string, len(existing))
	for _, t := range existing {
		oldByKey[t.Key] = t.Value
	}
	for i := range incoming {
		if incoming[i].Value == RedactedPlaceholder {
			if prev, ok := oldByKey[incoming[i].Key]; ok {
				incoming[i].Value = prev
			}
		}
	}
}

func restoreStepSecrets(incoming, existing []model.StepDefinition) {
	if len(incoming) == 0 || len(existing) == 0 {
		return
	}
	oldByID := make(map[string]model.StepDefinition, len(existing))
	for _, s := range existing {
		oldByID[s.Id] = s
	}
	for i := range incoming {
		prev, ok := oldByID[incoming[i].Id]
		if !ok {
			continue
		}
		if incoming[i].Config != nil && prev.Config != nil {
			for k, v := range incoming[i].Config {
				if s, isStr := v.(string); isStr && s == RedactedPlaceholder {
					if oldVal, exists := prev.Config[k]; exists {
						incoming[i].Config[k] = oldVal
					}
				}
			}
		}
		if incoming[i].HttpConfig != nil && prev.HttpConfig != nil && incoming[i].HttpConfig.Headers != nil && prev.HttpConfig.Headers != nil {
			for k, v := range incoming[i].HttpConfig.Headers {
				if v == RedactedPlaceholder {
					if oldVal, exists := prev.HttpConfig.Headers[k]; exists {
						incoming[i].HttpConfig.Headers[k] = oldVal
					}
				}
			}
		}
		if incoming[i].SmtpConfig != nil && prev.SmtpConfig != nil && incoming[i].SmtpConfig.Password == RedactedPlaceholder {
			incoming[i].SmtpConfig.Password = prev.SmtpConfig.Password
		}
		if incoming[i].MessagingConfig != nil && prev.MessagingConfig != nil && incoming[i].MessagingConfig.Headers != nil && prev.MessagingConfig.Headers != nil {
			for k, v := range incoming[i].MessagingConfig.Headers {
				if v == RedactedPlaceholder {
					if oldVal, exists := prev.MessagingConfig.Headers[k]; exists {
						incoming[i].MessagingConfig.Headers[k] = oldVal
					}
				}
			}
		}
		if incoming[i].AiConfig != nil && prev.AiConfig != nil && incoming[i].AiConfig.ApiKey == RedactedPlaceholder {
			incoming[i].AiConfig.ApiKey = prev.AiConfig.ApiKey
		}
	}
}

// RestoreRedactedDefinitionSecrets preserves existing stored secret values when an incoming
// update sends RedactedPlaceholder for masked fields.
func RestoreRedactedDefinitionSecrets(incoming, existing *model.WorkflowDefinition) {
	if incoming == nil || existing == nil {
		return
	}
	restoreConfigTuples(incoming.Config, existing.Config)
	restoreStepSecrets(incoming.Steps, existing.Steps)
}

// RestoreRedactedTemplateSecrets preserves existing stored secret values when an incoming
// template update sends RedactedPlaceholder for masked fields.
func RestoreRedactedTemplateSecrets(incoming, existing *model.WorkflowTemplate) {
	if incoming == nil || existing == nil {
		return
	}
	restoreConfigTuples(incoming.Config, existing.Config)
	restoreStepSecrets(incoming.Steps, existing.Steps)
}
