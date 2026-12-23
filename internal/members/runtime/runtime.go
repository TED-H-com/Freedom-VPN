// Package runtime constructs the member area's explicitly configured dependencies.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/billing"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/desiredstate"
	"github.com/TED-H-com/Freedom-VPN/internal/devices"
	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
	"github.com/TED-H-com/Freedom-VPN/internal/fup"
	"github.com/TED-H-com/Freedom-VPN/internal/members"
	"github.com/TED-H-com/Freedom-VPN/internal/members/httpadapter"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
	"github.com/TED-H-com/Freedom-VPN/internal/secretfile"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/api/presence"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

type Compiler interface {
	RecompileBatch(context.Context, []db.ClaimedEvent) ([]desiredstate.CompiledDesiredState, error)
}
type Services struct {
	HTTP                              httpadapter.Services
	Adapter                           *devices.NetBirdAdapter
	Compiler                          Compiler
	ReconcileInterval, DeviceInterval time.Duration
}

func New(pool *pgxpool.Pool, c config.Members, identity *devices.IdentityDiscovery, compiler Compiler) (*Services, error) {
	if e := c.Validate(); e != nil {
		return nil, e
	}
	if identity == nil {
		return nil, errors.New("member identity discovery required")
	}
	if pool == nil {
		return nil, errors.New("member database required")
	}
	ec, e := c.Entitlements()
	if e != nil {
		return nil, e
	}
	engine, e := entitlement.NewStore(ec)
	if e != nil {
		return nil, e
	}
	bs, e := NewBilling(pool, c, engine)
	if e != nil {
		return nil, e
	}
	// Validate the configured file at startup while retaining TokenFile's
	// per-request reload for rotation. Never retain or log the returned token.
	token := netbird.TokenFile(c.NetBirdTokenFile)
	if e := token.Problem(); e != nil {
		return nil, fmt.Errorf("cannot read NetBird token: %w", e)
	}
	bindings := devices.NetBirdBindings{Pool: pool}
	nb, e := netbird.New(netbird.Config{BaseURL: c.NetBirdURL, DeploymentID: c.NetBirdDeployment, Token: token, Bindings: bindings})
	if e != nil {
		return nil, e
	}
	adapter := &devices.NetBirdAdapter{Pool: pool, Client: nb, Bindings: bindings, DeploymentID: c.NetBirdDeployment, OverlayScope: c.OverlayScope, Identity: identity}
	return &Services{HTTP: httpadapter.Services{Members: &members.Service{Pool: pool, Entitlements: engine}, Devices: &devices.Service{Pool: pool, Entitlements: engine, Adapter: adapter}, Billing: bs, Connection: Connection(c), FairUse: FairUse(pool)}, Adapter: adapter, Compiler: compiler, ReconcileInterval: time.Duration(c.ReconcileSeconds) * time.Second, DeviceInterval: time.Duration(c.DeviceSyncSeconds) * time.Second}, nil
}

// Connection is what members are told to connect a device with: the NetBird
// management address derived from netbird_url and the optional support_email.
func Connection(c config.Members) *api.MemberConnection {
	out := api.MemberConnection{ManagementUrl: c.ManagementURL(), SupportEmail: presence.NewNullNullable[openapi_types.Email]()}
	if c.SupportEmail != "" {
		out.SupportEmail = presence.NewNullableWithValue(openapi_types.Email(c.SupportEmail))
	}
	return &out
}

// FairUse reads the tier the fair-use policy applies to each member from the
// stored fair-use state, for the admin member list and member page. It reads
// only; the fair-use sweep and usage ingestion compute and store the state.
func FairUse(pool *pgxpool.Pool) httpadapter.FairUseTiers {
	return fup.NewEngine(pool, nil, nil, nil)
}

// NewBilling builds the Stripe client, the payload vault and the billing
// service from a validated members configuration, as control and the worker
// use them. fvpn-billing-inventory uses it to queue replays.
func NewBilling(pool *pgxpool.Pool, c config.Members, engine *entitlement.Store) (*billing.Service, error) {
	provider, vault, err := LoadBillingCredentials(c)
	if err != nil {
		return nil, err
	}
	return billing.NewService(pool, provider, vault, engine, billing.Config{FullRefundPolicy: c.FullRefundPolicy, ReturnURLs: c.ReturnURLs, LeaseDuration: time.Duration(c.BillingLeaseSeconds) * time.Second, MaxWebhookBytes: c.MaxWebhookBytes, AllowedPriceIDs: c.PriceIDs})
}

// WithCompiler lets the policy/node domain supply its configured production
// compiler via the worker composition context, without ordering domain builds or
// inserting per-domain startup calls. No default rates or signer are invented.
type compilerContextKey struct{}

func WithCompiler(ctx context.Context, compiler Compiler) context.Context {
	return context.WithValue(ctx, compilerContextKey{}, compiler)
}
func CompilerFromContext(ctx context.Context) Compiler {
	compiler, _ := ctx.Value(compilerContextKey{}).(Compiler)
	return compiler
}

// LoadBillingCredentials builds the Stripe client and the payload vault from c and the
// files it names. Neither needs the database or the network.
func LoadBillingCredentials(c config.Members) (*billing.Stripe, *billing.Vault, error) {
	if c.LiveMode == nil {
		return nil, nil, errors.New("live_mode required")
	}
	provider, e := billing.NewStripe(billing.StripeConfig{APIKeyFile: c.APIKeyFile, WebhookSecretFiles: c.WebhookSecretFiles, LiveMode: *c.LiveMode, PortalSessionTTL: time.Duration(c.PortalTTLSeconds) * time.Second})
	if e != nil {
		return nil, nil, e
	}
	keys := map[string][]byte{}
	defer func() {
		for _, key := range keys {
			clear(key)
		}
	}()
	for id, path := range c.VaultKeyFiles {
		key, e := secretfile.Read(path, 32, 0)
		if e != nil {
			return nil, nil, &config.SettingError{Name: "vault_key_files", Err: errors.New("cannot read billing vault key")}
		}
		keys[id] = key
	}
	vault, e := billing.NewVault(c.VaultActiveKey, keys)
	if e != nil {
		return nil, nil, &config.SettingError{Name: "vault_key_files", Err: fmt.Errorf("%w: each key must be 32 bytes and vault_active_key must name one of them", e)}
	}
	return provider, vault, nil
}

// CheckStripeFiles makes the checks billing.NewStripe makes on the Stripe key
// file and each webhook secret file, and names the setting that fails. Nothing
// it reads is kept.
func CheckStripeFiles(c config.Members) error {
	unreadable := errors.New("must be a readable file of at most 4096 bytes that is not empty")
	if billing.CheckSecretFile(c.APIKeyFile) != nil {
		return &config.SettingError{Name: "api_key_file", Err: unreadable}
	}
	for i, path := range c.WebhookSecretFiles {
		if billing.CheckSecretFile(path) != nil {
			return &config.SettingError{Name: fmt.Sprintf("webhook_secret_files[%d]", i), Err: unreadable}
		}
	}
	return nil
}

// CheckFiles makes the checks New makes on c and the files it names that need
// no database or network: the entitlement settings, the Stripe key and each
// webhook secret, the billing vault keys and the NetBird token. fvpn-control
// and fvpn-worker run it for -check-config. A failure names the setting it
// came from; nothing it reads is kept.
func CheckFiles(c config.Members) error {
	if e := c.Validate(); e != nil {
		return e
	}
	ec, e := c.Entitlements()
	if e != nil {
		return e
	}
	if _, e = entitlement.NewStore(ec); e != nil {
		return e
	}
	if e = CheckStripeFiles(c); e != nil {
		return e
	}
	if _, _, e = LoadBillingCredentials(c); e != nil {
		return e
	}
	if e = netbird.TokenFile(c.NetBirdTokenFile).Problem(); e != nil {
		return &config.SettingError{Name: "netbird_token_file", Err: fmt.Errorf("cannot read NetBird token: %w", e)}
	}
	return nil
}
