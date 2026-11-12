package memory

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	sharedevidence "github.com/jiawei-wang-dev/WatchOps-Lite/internal/evidence"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
)

type FactValidator interface {
	ValidateChunks(context.Context, []string, fact.ValidationScope) (map[string]fact.ValidatedChunk, error)
}

type Limits struct {
	Episodic     int
	User         int
	Organization int
	MaxItemRunes int
}

type Service struct {
	store     Store
	validator FactValidator
	limits    Limits
}

func NewService(store Store, validator FactValidator, limits Limits) (*Service, error) {
	if store == nil || limits.Episodic <= 0 || limits.User <= 0 || limits.Organization <= 0 || limits.MaxItemRunes <= 0 {
		return nil, fmt.Errorf("%w: store and positive limits are required", ErrInvalidArgument)
	}
	return &Service{store: store, validator: validator, limits: limits}, nil
}

func (s *Service) AppendEpisodic(ctx context.Context, principal auth.Principal, value Record) error {
	value.Type, value.Scope = TypeEpisodic, ScopeUser
	if value.UserID == "" {
		value.UserID = principal.UserID
	}
	if !auth.OwnsResource(principal, value.UserID) {
		return ErrForbidden
	}
	return s.save(ctx, value)
}

func (s *Service) PutUserMemory(ctx context.Context, principal auth.Principal, value Record) error {
	value.Type, value.Scope = TypeUser, ScopeUser
	if value.UserID == "" {
		value.UserID = principal.UserID
	}
	if !auth.OwnsResource(principal, value.UserID) {
		return ErrForbidden
	}
	return s.save(ctx, value)
}

func (s *Service) DeleteUserMemory(ctx context.Context, principal auth.Principal, id string) error {
	value, err := s.store.Get(ctx, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if value.Type != TypeUser || !auth.OwnsResource(principal, value.UserID) {
		return ErrForbidden
	}
	return s.store.Delete(ctx, value.ID, principal.UserID)
}

func (s *Service) PutOrganizationMemory(ctx context.Context, principal auth.Principal, value Record) error {
	value.Type = TypeOrganization
	if value.Scope == ScopeGlobal {
		if !auth.CanManageGlobalResource(principal) {
			return ErrForbidden
		}
	} else if value.Scope == ScopeDepartment {
		if err := auth.RequireDepartment(principal, value.DepartmentID); err != nil {
			return ErrForbidden
		}
	} else {
		return fmt.Errorf("%w: organization scope is required", ErrInvalidArgument)
	}
	value.UserID = ""
	return s.save(ctx, value)
}

func (s *Service) save(ctx context.Context, value Record) error {
	value.Content = strings.TrimSpace(value.Content)
	if containsSensitive(value.Content) {
		return fmt.Errorf("%w: sensitive or private reasoning content is forbidden", ErrInvalidArgument)
	}
	if value.ID == "" {
		identity := value.UserID + ":" + value.Key + ":" + string(value.DepartmentID)
		if value.Type == TypeEpisodic && value.OccurredAt != nil {
			identity += ":" + value.OccurredAt.UTC().Format(time.RFC3339Nano) + ":" + value.Content
		}
		value.ID = sharedevidence.StableID("MEM", string(value.Type), identity)
	}
	if value.Metadata == nil {
		value.Metadata = map[string]string{}
	}
	if err := value.Validate(s.limits.MaxItemRunes); err != nil {
		return err
	}
	return s.store.Save(ctx, value)
}

func (s *Service) Query(ctx context.Context, principal auth.Principal, query Query) ([]Candidate, error) {
	started := time.Now()
	if query.UserID == "" {
		query.UserID = principal.UserID
	}
	if !auth.OwnsResource(principal, query.UserID) || query.AsOf.IsZero() {
		return nil, ErrForbidden
	}
	effective := auth.IntersectDepartments(query.AllowedDepartments, principal.DepartmentScope)
	if len(query.AllowedDepartments) > 0 && len(effective) == 0 {
		return []Candidate{}, nil
	}
	limits := []struct {
		kind  Type
		value int
	}{{TypeEpisodic, boundedLimit(query.EpisodicLimit, s.limits.Episodic)},
		{TypeUser, boundedLimit(query.UserLimit, s.limits.User)},
		{TypeOrganization, boundedLimit(query.OrganizationLimit, s.limits.Organization)}}
	records := make([]Record, 0)
	for _, limit := range limits {
		values, err := s.store.List(ctx, limit.kind, query.UserID, departmentStrings(effective), limit.value)
		if err != nil {
			metrics.ObserveCampusMemoryQuery("error", 0, 0, time.Since(started))
			return nil, err
		}
		records = append(records, values...)
	}
	candidates := make([]Candidate, 0, len(records))
	documentChunks := make([]string, 0)
	for _, value := range records {
		candidate := candidateFromRecord(value, query.Purpose)
		if value.Type == TypeOrganization && value.Provenance.Type == ProvenanceDocumentDerived {
			documentChunks = append(documentChunks, value.Provenance.SourceRefs.ChunkID)
		}
		candidates = append(candidates, candidate)
	}
	validated := map[string]fact.ValidatedChunk{}
	if len(documentChunks) > 0 && s.validator != nil && len(effective) > 0 {
		var err error
		validated, err = s.validator.ValidateChunks(ctx, documentChunks, fact.ValidationScope{AllowedDepartments: effective, AsOf: query.AsOf})
		if err != nil {
			metrics.ObserveCampusMemoryQuery("error", len(candidates), 0, time.Since(started))
			return nil, err
		}
	}
	filtered := 0
	for index := range candidates {
		if candidates[index].Type != TypeOrganization || candidates[index].Provenance.Type != ProvenanceDocumentDerived {
			continue
		}
		chunk, ok := validated[candidates[index].Provenance.SourceRefs.ChunkID]
		refs := candidates[index].Provenance.SourceRefs
		if !ok || chunk.Chunk.DocumentID != refs.DocumentID || chunk.Chunk.VersionID != refs.VersionID {
			candidates[index].Stale, candidates[index].Valid = true, false
			filtered++
		}
	}
	metrics.ObserveCampusMemoryQuery("success", len(candidates), filtered, time.Since(started))
	return candidates, nil
}

func candidateFromRecord(value Record, purpose string) Candidate {
	keys := []string{}
	if value.Key != "" {
		keys = append(keys, value.Key)
	}
	if key := strings.TrimSpace(value.Metadata["requirement_key"]); key != "" {
		keys = append(keys, key)
	}
	return Candidate{ID: value.ID, Type: value.Type, Owner: value.UserID, Scope: value.Scope,
		Content: value.Content, DepartmentID: value.DepartmentID, OccurredAt: value.OccurredAt,
		CreatedAt: value.CreatedAt, Importance: value.Importance, Relevance: relevance(value.Content, purpose),
		Confidence: value.Confidence, Provenance: value.Provenance, Keys: keys, Valid: true, Metadata: value.Metadata}
}

func relevance(content, purpose string) float64 {
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(purpose)))
	if len(terms) == 0 {
		return 0
	}
	matches := 0
	lower := strings.ToLower(content)
	for _, term := range terms {
		if strings.Contains(lower, term) {
			matches++
		}
	}
	return float64(matches) / float64(len(terms))
}

func boundedLimit(requested, maximum int) int {
	if requested <= 0 || requested > maximum {
		return maximum
	}
	return requested
}

func containsSensitive(value string) bool {
	lower := strings.ToLower(value)
	for _, forbidden := range []string{"passwordhash", "password_hash", "password=", "password:", `"password"`,
		"bearer ", "hmac secret", "hmac_secret", "chain-of-thought", "chain of thought", "internal reasoning"} {
		if strings.Contains(lower, forbidden) {
			return true
		}
	}
	return utf8.RuneCountInString(value) == 0
}

func sortCandidates(values []Candidate) {
	sort.SliceStable(values, func(i, j int) bool {
		if values[i].Importance != values[j].Importance {
			return values[i].Importance > values[j].Importance
		}
		return values[i].ID < values[j].ID
	})
}
