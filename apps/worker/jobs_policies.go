package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/desiredstate"
	"github.com/TED-H-com/Freedom-VPN/internal/fup"
	membersruntime "github.com/TED-H-com/Freedom-VPN/internal/members/runtime"
	"github.com/TED-H-com/Freedom-VPN/internal/operations"
	usagepkg "github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
)

// FUPCompiler exposes Fair-Use evaluation and node rate-policy compilation to
// the desired-state domain via the worker composition context (§11.2, §11.3, D-026).
type FUPCompiler interface {
	EvaluateAndBuildMemberRatePolicy(ctx context.Context, memberID uuid.UUID, periodID string, planRate, nodeCap *api.RatePair) (api.MemberRatePolicy, *fup.EvaluationResult, error)
	Compute(ctx context.Context, in fup.ComputeInput) (*fup.EvaluationResult, error)
	Flush(ctx context.Context, now time.Time) ([]*fup.EvaluationResult, error)
}

// PoliciesServices holds explicitly configured worker dependencies for the
// policies and Fair-Use domain.
type PoliciesServices struct {
	Pool      *pgxpool.Pool
	Config    config.PoliciesConfig
	FUPEngine *fup.Engine
	FUPWorker *fup.Worker
	Compiler  membersruntime.Compiler
}

// EvaluateAndBuildMemberRatePolicy implements FUPCompiler.
func (s *PoliciesServices) EvaluateAndBuildMemberRatePolicy(
	ctx context.Context,
	memberID uuid.UUID,
	periodID string,
	planRate, nodeCap *api.RatePair,
) (api.MemberRatePolicy, *fup.EvaluationResult, error) {
	eval, err := s.FUPEngine.Compute(ctx, fup.ComputeInput{
		MemberID: memberID,
		PeriodID: periodID,
	})
	if err != nil {
		return api.MemberRatePolicy{}, nil, err
	}
	return fup.BuildNodeMemberRatePolicy(eval, planRate, nodeCap), eval, nil
}

// Compute implements FUPCompiler.
func (s *PoliciesServices) Compute(ctx context.Context, in fup.ComputeInput) (*fup.EvaluationResult, error) {
	return s.FUPEngine.Compute(ctx, in)
}

// Flush implements FUPCompiler.
func (s *PoliciesServices) Flush(ctx context.Context, now time.Time) ([]*fup.EvaluationResult, error) {
	return s.FUPWorker.Flush(ctx, now)
}

type policiesContextKey struct{}
type fupCompilerContextKey struct{}

// WithPolicies supplies immutable policies worker dependencies via Built.Context.
func WithPolicies(ctx context.Context, s *PoliciesServices) context.Context {
	return context.WithValue(ctx, policiesContextKey{}, s)
}

// PoliciesFromContext retrieves the PoliciesServices attached to the worker context.
func PoliciesFromContext(ctx context.Context) *PoliciesServices {
	s, _ := ctx.Value(policiesContextKey{}).(*PoliciesServices)
	return s
}

// WithFUPCompiler attaches a FUPCompiler to the worker composition context so
// the desired-state domain can evaluate member Fair-Use policies without
// ordering domain builds.
func WithFUPCompiler(ctx context.Context, c FUPCompiler) context.Context {
	return context.WithValue(ctx, fupCompilerContextKey{}, c)
}

// FUPCompilerFromContext returns the FUPCompiler from the worker context.
func FUPCompilerFromContext(ctx context.Context) FUPCompiler {
	c, _ := ctx.Value(fupCompilerContextKey{}).(FUPCompiler)
	return c
}

// NewPoliciesServices constructs the policies and Fair-Use worker services from
// explicit configuration and database pool.
func NewPoliciesServices(pool *pgxpool.Pool, pCfg config.PoliciesConfig, compiler membersruntime.Compiler) (*PoliciesServices, error) {
	if err := pCfg.Validate(); err != nil {
		return nil, err
	}
	var usageReader fup.UsageReader
	if pool != nil {
		uSvc, err := usagepkg.NewService(usagepkg.Config{Pool: pool})
		if err != nil {
			return nil, err
		}
		usageReader = fup.NewUsageServiceReader(uSvc, pool)
	}
	engine := fup.NewEngine(pool, usageReader, nil, nil)
	if pCfg.FUPMode != "" {
		engine.SetModeOverride(pCfg.FUPMode)
	}
	fupW := fup.NewWorker(engine)
	return &PoliciesServices{
		Pool:      pool,
		Config:    pCfg,
		FUPEngine: engine,
		FUPWorker: fupW,
		Compiler:  compiler,
	}, nil
}

func policies() Domain {
	return NewPoliciesDomain(nil, nil)
}

// NewPoliciesDomain constructs the worker Domain for policy activation and
// Fair-Use evaluation (§11, §14.5, D-045). When cfg is nil, settings are
// loaded from Dependencies.Config.PoliciesConfigFile via config.LoadPolicies.
func NewPoliciesDomain(cfg *config.PoliciesConfig, compiler membersruntime.Compiler) Domain {
	return Domain{
		Name: "policies",
		Describe: func() registration {
			return registration{Jobs: policyJobs(), Runners: []Runner{policiesRunner(nil, nil)}}
		},
		Build: func(_ context.Context, d Dependencies) (Built, error) {
			if err := config.ValidatePoliciesCentralBounds(d.Config); err != nil {
				return Built{}, err
			}
			var pCfg config.PoliciesConfig
			if cfg != nil {
				if err := cfg.Validate(); err != nil {
					return Built{}, err
				}
				pCfg = *cfg
			} else {
				var err error
				pCfg, err = config.LoadPolicies(d.Config.PoliciesConfigFile)
				if err != nil {
					return Built{}, err
				}
			}
			s, err := NewPoliciesServices(d.Pool, pCfg, compiler)
			if err != nil {
				return Built{}, err
			}
			// Open always supplies a registry; a Build called directly without
			// one (composition tests in other packages) still logs the mode.
			if d.Metrics != nil {
				if err := fup.RegisterModeOverride(d.Metrics, s.FUPEngine, "policies"); err != nil {
					return Built{}, err
				}
			}
			logger := d.Logger
			if logger == nil {
				logger = slog.Default()
			}
			logger.Info("fair-use mode override loaded", "engine", "policies", "fup_mode", fup.ModeOverrideLabel(s.FUPEngine))
			return (Built{
				Jobs: PolicyJobs(),
				Context: func(ctx context.Context) context.Context {
					ctx = WithPolicies(ctx, s)
					ctx = WithFUPCompiler(ctx, s)
					if s.Compiler != nil && membersruntime.CompilerFromContext(ctx) == nil {
						ctx = membersruntime.WithCompiler(ctx, s.Compiler)
					}
					return ctx
				},
			}).withRunners(policiesRunner(s, logger)), nil
		},
	}
}

// PolicyJobs returns a fresh registry of policy and Fair-Use outbox handlers.
func PolicyJobs() Registry { return policyJobs().handlers() }

func policyJobs() jobRegistrations {
	r := jobRegistrations{}
	for _, name := range []string{
		"policy.activated",
		"fup.evaluate",
		"fup.member_generation_changed",
	} {
		r.Register(name, 1, policyJob)
	}
	return r
}

func policyJob(ctx context.Context, event db.ClaimedEvent) (string, error) {
	s := PoliciesFromContext(ctx)
	if s == nil || s.Pool == nil || s.FUPWorker == nil {
		return "", errors.New("policies worker dependencies required")
	}
	if event.SchemaVersion != 1 {
		return "", errors.New("unsupported policies event schema")
	}
	switch event.EventType {
	case "policy.activated":
		return handlePolicyActivated(ctx, s, event)
	case "fup.evaluate":
		return handleFUPEvaluate(ctx, s, event)
	case "fup.member_generation_changed":
		return handleFUPMemberGenerationChanged(ctx, s, event)
	default:
		return "", errors.New("unowned policy event")
	}
}

func handlePolicyActivated(ctx context.Context, s *PoliciesServices, event db.ClaimedEvent) (string, error) {
	pool := s.Pool
	var payload struct {
		DefinitionID string `json:"definition_id"`
		Type         string `json:"type"`
		RevisionID   string `json:"revision_id"`
		Generation   string `json:"generation"`
		OperationID  string `json:"operation_id"`
	}
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return "", fmt.Errorf("policies worker: decode policy.activated payload: %w", err)
	}
	defID, err := uuid.Parse(payload.DefinitionID)
	if err != nil {
		return "", fmt.Errorf("policies worker: invalid definition_id: %w", err)
	}
	if _, err := uuid.Parse(payload.RevisionID); err != nil {
		return "", fmt.Errorf("policies worker: invalid revision_id: %w", err)
	}

	// Read back committed policy_definitions state to verify activation evidence.
	var activeRevID *uuid.UUID
	var curGenStr string
	if err := pool.QueryRow(ctx, `
		SELECT active_revision_id, generation::text
		FROM policy_definitions
		WHERE id = $1
	`, defID).Scan(&activeRevID, &curGenStr); err != nil {
		return "", fmt.Errorf("policies worker: read back policy_definitions: %w", err)
	}
	if activeRevID == nil {
		return "", errors.New("policies worker: policy definition has no active revision")
	}

	// When a fair_use or plan policy is activated, run a coalesced FUP sweep across active members.
	if payload.Type == string(api.PolicyTypeFairUse) || payload.Type == string(api.PolicyTypePlan) {
		batchLimit := s.Config.FUPBatchSize
		if batchLimit <= 0 {
			batchLimit = 64
		}
		rows, err := pool.Query(ctx, `SELECT id FROM members WHERE status = 'active' ORDER BY id LIMIT $1`, batchLimit)
		if err != nil {
			return "", fmt.Errorf("policies worker: query active members for FUP sweep: %w", err)
		}
		var memberIDs []uuid.UUID
		for rows.Next() {
			var mid uuid.UUID
			if err := rows.Scan(&mid); err != nil {
				rows.Close()
				return "", err
			}
			memberIDs = append(memberIDs, mid)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return "", err
		}
		if len(memberIDs) > 0 {
			periodID := fup.CurrentUTCMonthPeriodID(time.Now().UTC())
			s.FUPWorker.ScheduleMemberSweep(memberIDs, periodID)
			if _, err := s.FUPWorker.Flush(ctx, time.Now().UTC()); err != nil {
				return "", fmt.Errorf("policies worker: FUP flush on policy activation: %w", err)
			}
		}
	}

	// Fair-Use activation changes the fleet generation and the member rate policies
	// the sweep just wrote. Recompile the serving exits before the operation can
	// report desired_state_compile succeeded. A policies-only worker has no compiler
	// and keeps the previous read-back transition.
	if payload.Type == string(api.PolicyTypeFairUse) {
		if err := recompilePolicyEvent(ctx, s, event); err != nil {
			return "", err
		}
	}

	evidenceRef := "policy_definition:" + defID.String()

	// Transition the policy.activate operation's desired_state_compile step to succeeded with read-back evidence.
	if payload.OperationID != "" {
		opID, err := uuid.Parse(payload.OperationID)
		if err == nil && opID != uuid.Nil {
			var genPtr *decstr.U64
			if gen, err := decstr.Parse(payload.Generation); err == nil {
				genPtr = &gen
			}
			err = db.InTx(ctx, pool, db.TxOptions{}, func(tx pgx.Tx) error {
				var opStatus string
				if err := tx.QueryRow(ctx, `SELECT status FROM operations WHERE id = $1 FOR UPDATE`, opID).Scan(&opStatus); err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						return nil
					}
					return err
				}
				if opStatus == string(api.OperationStatusSucceeded) || opStatus == string(api.OperationStatusSuperseded) {
					return nil
				}
				return operations.Transition(
					ctx,
					tx,
					opID,
					"desired_state_compile",
					api.OperationStepStatusSucceeded,
					&operations.Evidence{
						Reference:  evidenceRef,
						ObservedAt: time.Now().UTC(),
					},
					nil,
					genPtr,
				)
			})
			if err != nil {
				return "", fmt.Errorf("policies worker: transition operation %s: %w", opID, err)
			}
		}
	}

	return evidenceRef, nil
}

func handleFUPEvaluate(ctx context.Context, s *PoliciesServices, event db.ClaimedEvent) (string, error) {
	var payload struct {
		MemberID         string `json:"member_id"`
		PeriodID         string `json:"period_id"`
		AllowRelaxation  bool   `json:"allow_relaxation"`
		RelaxationReason string `json:"relaxation_reason"`
	}
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return "", fmt.Errorf("fup worker: decode fup.evaluate payload: %w", err)
	}
	memberID, err := uuid.Parse(payload.MemberID)
	if err != nil {
		return "", fmt.Errorf("fup worker: invalid member_id: %w", err)
	}
	periodID := payload.PeriodID
	if periodID == "" {
		periodID = fup.CurrentUTCMonthPeriodID(time.Now().UTC())
	}

	// The shadow branch of Engine.Compute keeps the member's generation, so a
	// state that leaves enforce emits no fup.member_generation_changed. Read the
	// stored mode first; a move to shadow then recompiles the carrying exits here.
	var prevMode string
	if err := s.Pool.QueryRow(ctx, `SELECT mode FROM fup_member_states WHERE member_id = $1 AND period_id = $2`, memberID, periodID).Scan(&prevMode); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("fup worker: read stored fair-use mode: %w", err)
	}

	if payload.AllowRelaxation {
		s.FUPWorker.NotifyLedgerCorrection(memberID, periodID, payload.RelaxationReason)
	} else {
		s.FUPWorker.NotifyLedgerChange(memberID, periodID)
	}
	results, err := s.FUPWorker.Flush(ctx, time.Now().UTC())
	if err != nil {
		return "", fmt.Errorf("fup worker: flush evaluation: %w", err)
	}
	for _, res := range results {
		if res == nil || res.MemberID != memberID || res.PeriodID != periodID {
			continue
		}
		if prevMode == string(api.FairUsePayloadModeEnforce) && res.Mode == api.FairUsePayloadModeShadow && !res.GenerationIncremented && !res.LatePeriodEvent {
			if err := recompileMemberRates(ctx, s, memberID); err != nil {
				return "", err
			}
		}
		break
	}
	if len(results) == 0 {
		return "member:" + memberID.String(), nil
	}
	return "fup_evaluation:" + results[0].EvaluationID.String(), nil
}

// recompileMemberRates recompiles the exits carrying one member, as a
// fup.member_generation_changed event would. The compiler's replay check
// compares the member's mode as well as its generation, so a mode change alone
// produces a new envelope.
func recompileMemberRates(ctx context.Context, s *PoliciesServices, memberID uuid.UUID) error {
	payload, err := canonjson.Marshal(map[string]any{"member_id": memberID.String()})
	if err != nil {
		return err
	}
	return recompilePolicyEvent(ctx, s, db.ClaimedEvent{OutboxEvent: db.OutboxEvent{
		AggregateID:   memberID,
		AggregateType: "member",
		EventType:     desiredstate.EventFUPMemberGenerationChanged,
		SchemaVersion: 1,
		Payload:       payload,
	}})
}

func handleFUPMemberGenerationChanged(ctx context.Context, s *PoliciesServices, event db.ClaimedEvent) (string, error) {
	var stateID uuid.UUID
	err := s.Pool.QueryRow(ctx, `
		SELECT id FROM fup_member_states WHERE id = $1
	`, event.AggregateID).Scan(&stateID)
	if err != nil {
		return "", fmt.Errorf("fup worker: read back fup_member_states %s: %w", event.AggregateID, err)
	}
	if err := recompilePolicyEvent(ctx, s, event); err != nil {
		return "", err
	}
	return "fup_member_state:" + stateID.String(), nil
}

// recompilePolicyEvent hands one outbox event to the desired-state compiler.
// RecompileBatch coalesces to one compile per exit and skips a replay whose
// envelope is already current. No compiler means this worker does not own
// desired state; the caller still completes its own read-back.
func recompilePolicyEvent(ctx context.Context, s *PoliciesServices, event db.ClaimedEvent) error {
	compiler := s.Compiler
	if compiler == nil {
		compiler = membersruntime.CompilerFromContext(ctx)
	}
	if compiler == nil {
		return nil
	}
	if _, err := compiler.RecompileBatch(ctx, []db.ClaimedEvent{event}); err != nil {
		return fmt.Errorf("policies worker: recompile desired state: %w", err)
	}
	return nil
}
