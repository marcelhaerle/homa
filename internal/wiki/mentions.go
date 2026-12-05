package wiki

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"homa/internal/db"
)

const (
	// MentionTypeNode is the mentionable type key for Inventory Nodes.
	MentionTypeNode = "node"
	// MentionTypePage is the mentionable type key for Wiki Pages.
	MentionTypePage = "page"

	defaultAutocompleteLimit = 10
	maxAutocompleteLimit     = 50
)

// mentionPattern matches stored Mentions in the ADR-0003 format: [[<type>:<id>|<label>]].
var mentionPattern = regexp.MustCompile(`\[\[([a-z][a-z0-9_]*):([^\[\]|\s]+)\|([^\[\]\r\n]+)\]\]`)

// MentionKey uniquely identifies a Mention target by type and ID.
type MentionKey struct {
	Type string
	ID   string
}

// ParsedMention is a parsed Mention token from a Wiki Page body.
type ParsedMention struct {
	Type  string
	ID    string
	Label string
}

// MentionTargetInfo holds the current live metadata for a mentionable target.
type MentionTargetInfo struct {
	Type      string
	ID        string
	Label     string
	DetailURL string
	Context   string
}

// MentionSearchResult is a single autocomplete candidate returned across mentionable types.
type MentionSearchResult struct {
	Type      string `json:"type" doc:"Mentionable type key (e.g. node, page)"`
	ID        string `json:"id" doc:"Target identifier"`
	Label     string `json:"label" doc:"Current display label"`
	DetailURL string `json:"detail_url" doc:"Frontend detail URL for this target"`
	Context   string `json:"context,omitempty" doc:"Secondary context to disambiguate results (e.g. parent node or Page Path)"`
}

// ResolvedMention describes a Mention target attached to a Wiki Page response.
type ResolvedMention struct {
	Type      string `json:"type" doc:"Mentionable type key (e.g. node, page)"`
	ID        string `json:"id" doc:"Target identifier"`
	Label     string `json:"label" doc:"Current target label, or last-known label when deleted"`
	DetailURL string `json:"detail_url,omitempty" doc:"Frontend detail URL when target exists"`
	Deleted   bool   `json:"deleted" doc:"True when the target no longer exists"`
}

// MentionableType describes a single mentionable type registered with MentionRegistry.
type MentionableType struct {
	TypeKey     string
	DisplayName string
	Resolve     func(ctx context.Context, ids []string) (map[string]MentionTargetInfo, error)
	Search      func(ctx context.Context, query string, limit int) ([]MentionSearchResult, error)
}

// MentionRegistry holds all registered mentionable types and coordinates resolution and autocomplete.
type MentionRegistry struct {
	order  []string
	byType map[string]MentionableType
}

// NewMentionRegistry creates an empty MentionRegistry.
func NewMentionRegistry() *MentionRegistry {
	return &MentionRegistry{
		byType: make(map[string]MentionableType),
	}
}

// Register registers or replaces a MentionableType in the registry.
func (r *MentionRegistry) Register(spec MentionableType) {
	key := strings.TrimSpace(spec.TypeKey)
	if key == "" {
		return
	}
	spec.TypeKey = key
	if _, exists := r.byType[key]; !exists {
		r.order = append(r.order, key)
	}
	r.byType[key] = spec
}

// Lookup returns the registered MentionableType for typeKey, if present.
func (r *MentionRegistry) Lookup(typeKey string) (MentionableType, bool) {
	if r == nil {
		return MentionableType{}, false
	}
	spec, ok := r.byType[strings.TrimSpace(typeKey)]
	return spec, ok
}

// Resolve batch-resolves all referenced targets across registered mentionable types.
// Missing or unregistered targets are omitted from the returned map.
func (r *MentionRegistry) Resolve(ctx context.Context, mentions []ParsedMention) (map[MentionKey]MentionTargetInfo, error) {
	if r == nil || len(mentions) == 0 {
		return map[MentionKey]MentionTargetInfo{}, nil
	}

	idsByType := make(map[string][]string)
	seen := make(map[MentionKey]struct{}, len(mentions))
	for _, m := range mentions {
		key := MentionKey{Type: m.Type, ID: m.ID}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		idsByType[m.Type] = append(idsByType[m.Type], m.ID)
	}

	out := make(map[MentionKey]MentionTargetInfo, len(seen))
	for typeKey, ids := range idsByType {
		spec, ok := r.byType[typeKey]
		if !ok || spec.Resolve == nil {
			continue
		}
		resolved, err := spec.Resolve(ctx, ids)
		if err != nil {
			return nil, fmt.Errorf("resolve %s mentions: %w", typeKey, err)
		}
		for id, info := range resolved {
			if info.Type == "" {
				info.Type = typeKey
			}
			if info.ID == "" {
				info.ID = id
			}
			out[MentionKey{Type: typeKey, ID: id}] = info
		}
	}
	return out, nil
}

// Search fans out an autocomplete query across every registered mentionable type
// and returns ranked results capped to limit.
func (r *MentionRegistry) Search(ctx context.Context, rawQuery string, limit int) ([]MentionSearchResult, error) {
	if limit <= 0 {
		limit = defaultAutocompleteLimit
	}
	if limit > maxAutocompleteLimit {
		limit = maxAutocompleteLimit
	}
	if r == nil || len(r.order) == 0 {
		return []MentionSearchResult{}, nil
	}

	query := strings.TrimSpace(rawQuery)
	q := strings.ToLower(query)

	type scoredResult struct {
		result MentionSearchResult
		score  int
		label  string
	}

	scored := make([]scoredResult, 0)
	for _, typeKey := range r.order {
		spec := r.byType[typeKey]
		if spec.Search == nil {
			continue
		}
		hits, err := spec.Search(ctx, query, limit)
		if err != nil {
			return nil, fmt.Errorf("search %s mentions: %w", typeKey, err)
		}
		for _, hit := range hits {
			if hit.Type == "" {
				hit.Type = typeKey
			}
			scored = append(scored, scoredResult{
				result: hit,
				score:  mentionMatchScore(hit.Label, hit.Context, q),
				label:  strings.ToLower(hit.Label),
			})
		}
	}

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score < scored[j].score
		}
		if scored[i].label != scored[j].label {
			return scored[i].label < scored[j].label
		}
		if scored[i].result.Type != scored[j].result.Type {
			return scored[i].result.Type < scored[j].result.Type
		}
		return scored[i].result.ID < scored[j].result.ID
	})

	if len(scored) > limit {
		scored = scored[:limit]
	}

	out := make([]MentionSearchResult, 0, len(scored))
	for _, s := range scored {
		out = append(out, s.result)
	}
	return out, nil
}

// ParseMentions extracts all [[<type>:<id>|<label>]] tokens from Markdown prose
// (excluding fenced code blocks and inline code spans) in order.
func ParseMentions(body string) []ParsedMention {
	var out []ParsedMention
	transformMarkdownProse(body, func(prose string) string {
		for _, m := range mentionPattern.FindAllStringSubmatch(prose, -1) {
			out = append(out, ParsedMention{
				Type:  m[1],
				ID:    m[2],
				Label: m[3],
			})
		}
		return prose
	})
	return out
}

// FormatMention serializes a Mention in the ADR-0003 storage format [[<type>:<id>|<label>]].
func FormatMention(targetType, targetID, label string) string {
	return fmt.Sprintf("[[%s:%s|%s]]", targetType, targetID, sanitizeMentionLabel(label))
}

func sanitizeMentionLabel(label string) string {
	cleaned := strings.NewReplacer("[", " ", "]", " ", "\r", " ", "\n", " ").Replace(label)
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return "untitled"
	}
	return cleaned
}

// RefreshMentionLabels updates live target labels in Markdown prose (skipping fenced
// code blocks and inline code spans) to their current names while leaving deleted targets
// untouched with their last-known labels, and returns the deduplicated Mention index
// records to persist for sourcePageID.
func RefreshMentionLabels(
	sourcePageID string,
	body string,
	resolved map[MentionKey]MentionTargetInfo,
) (string, []db.WikiMentionRecord) {
	seen := make(map[MentionKey]int)
	records := make([]db.WikiMentionRecord, 0)

	refreshedBody := transformMarkdownProse(body, func(prose string) string {
		return mentionPattern.ReplaceAllStringFunc(prose, func(token string) string {
			parts := mentionPattern.FindStringSubmatch(token)
			if len(parts) != 4 {
				return token
			}
			targetType, targetID, storedLabel := parts[1], parts[2], parts[3]
			key := MentionKey{Type: targetType, ID: targetID}

			effectiveLabel := storedLabel
			replacement := token
			if info, ok := resolved[key]; ok && strings.TrimSpace(info.Label) != "" {
				effectiveLabel = sanitizeMentionLabel(info.Label)
				replacement = FormatMention(targetType, targetID, effectiveLabel)
			}

			if idx, exists := seen[key]; exists {
				records[idx].Label = effectiveLabel
			} else {
				seen[key] = len(records)
				records = append(records, db.WikiMentionRecord{
					SourcePageID: sourcePageID,
					TargetType:   targetType,
					TargetID:     targetID,
					Label:        effectiveLabel,
				})
			}
			return replacement
		})
	})

	return refreshedBody, records
}

// transformMarkdownProse applies fn only to prose segments outside fenced code blocks
// (``` or ~~~) and inline code spans (`...`).
func transformMarkdownProse(body string, fn func(string) string) string {
	var out strings.Builder
	out.Grow(len(body))

	var proseBuf strings.Builder
	flushProse := func() {
		if proseBuf.Len() > 0 {
			out.WriteString(fn(proseBuf.String()))
			proseBuf.Reset()
		}
	}

	var fenceChar byte
	fenceLen := 0
	lines := strings.SplitAfter(body, "\n")

	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if fenceChar != 0 {
			out.WriteString(line)
			if isClosingFence(trimmed, fenceChar, fenceLen) {
				fenceChar = 0
				fenceLen = 0
			}
			continue
		}

		if ch, n := openingFence(trimmed); n >= 3 {
			flushProse()
			fenceChar = ch
			fenceLen = n
			out.WriteString(line)
			continue
		}

		// Process inline code spans within this line.
		i := 0
		for i < len(line) {
			if line[i] != '`' {
				proseBuf.WriteByte(line[i])
				i++
				continue
			}
			ticks := 0
			for i+ticks < len(line) && line[i+ticks] == '`' {
				ticks++
			}
			closeRel := findClosingBackticks(line[i+ticks:], ticks)
			if closeRel == -1 {
				// Unmatched backticks are literal prose.
				proseBuf.WriteString(line[i : i+ticks])
				i += ticks
				continue
			}
			flushProse()
			end := i + ticks + closeRel + ticks
			out.WriteString(line[i:end])
			i = end
		}
	}

	flushProse()
	return out.String()
}

func openingFence(trimmedLine string) (byte, int) {
	if len(trimmedLine) < 3 {
		return 0, 0
	}
	ch := trimmedLine[0]
	if ch != '`' && ch != '~' {
		return 0, 0
	}
	n := 0
	for n < len(trimmedLine) && trimmedLine[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0
	}
	// Backtick info strings may not contain backticks (CommonMark spec).
	if ch == '`' && strings.ContainsRune(trimmedLine[n:], '`') {
		return 0, 0
	}
	return ch, n
}

func isClosingFence(trimmedLine string, ch byte, minLen int) bool {
	n := 0
	for n < len(trimmedLine) && trimmedLine[n] == ch {
		n++
	}
	if n < minLen {
		return false
	}
	return strings.TrimSpace(trimmedLine[n:]) == ""
}

func findClosingBackticks(s string, count int) int {
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		run := 0
		for i+run < len(s) && s[i+run] == '`' {
			run++
		}
		if run == count {
			return i
		}
		i += run
	}
	return -1
}

func buildResolvedMentions(mentions []ParsedMention, live map[MentionKey]MentionTargetInfo) []ResolvedMention {
	if len(mentions) == 0 {
		return []ResolvedMention{}
	}
	seen := make(map[MentionKey]struct{}, len(mentions))
	out := make([]ResolvedMention, 0, len(mentions))
	for _, m := range mentions {
		key := MentionKey{Type: m.Type, ID: m.ID}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		if info, ok := live[key]; ok {
			out = append(out, ResolvedMention{
				Type:      m.Type,
				ID:        m.ID,
				Label:     info.Label,
				DetailURL: info.DetailURL,
				Deleted:   false,
			})
			continue
		}
		out = append(out, ResolvedMention{
			Type:    m.Type,
			ID:      m.ID,
			Label:   m.Label,
			Deleted: true,
		})
	}
	return out
}

func mentionMatchScore(label, ctxText, q string) int {
	if q == "" {
		return 0
	}
	lowerLabel := strings.ToLower(label)
	if lowerLabel == q {
		return 0
	}
	if strings.HasPrefix(lowerLabel, q) {
		return 1
	}
	if strings.Contains(lowerLabel, q) {
		return 2
	}
	if ctxText != "" && strings.Contains(strings.ToLower(ctxText), q) {
		return 3
	}
	return 4
}

// NodeMentionStore is the narrow read interface required to register Inventory Nodes
// in the Wiki mentionable registry.
type NodeMentionStore interface {
	ListAllNodes(ctx context.Context) ([]db.NodeRecord, error)
}

// InventoryMentionStore is the narrow read interface required to register all
// inventory Entity types in the Wiki mentionable registry.
type InventoryMentionStore interface {
	ListAllNodes(ctx context.Context) ([]db.NodeRecord, error)
	ListAllSubnets(ctx context.Context) ([]db.SubnetRecord, error)
	ListAllIPAllocations(ctx context.Context) ([]db.IPAllocationRecord, error)
	ListAllServices(ctx context.Context) ([]db.ServiceRecord, error)
	ListAllDNSZones(ctx context.Context) ([]db.DNSZoneRecord, error)
	ListAllDNSRecords(ctx context.Context) ([]db.DNSRecordRow, error)
	ListAllReverseProxyRoutes(ctx context.Context) ([]db.ReverseProxyRouteRecord, error)
}

// AutomationTargetMentionStore is the narrow read interface required to register
// Automation Targets in the Wiki mentionable registry.
type AutomationTargetMentionStore interface {
	ListAllTargets(ctx context.Context) ([]db.AutomationTargetRecord, error)
}

// CheckMentionStore is the narrow read interface required to register
// monitoring Checks in the Wiki mentionable registry.
type CheckMentionStore interface {
	ListAllChecks(ctx context.Context) ([]db.CheckRecord, error)
}

// NewNodeMentionable builds the MentionableType registration for Inventory Nodes.
func NewNodeMentionable(store NodeMentionStore) MentionableType {
	return MentionableType{
		TypeKey:     MentionTypeNode,
		DisplayName: "Node",
		Resolve: func(ctx context.Context, ids []string) (map[string]MentionTargetInfo, error) {
			if store == nil || len(ids) == 0 {
				return map[string]MentionTargetInfo{}, nil
			}
			nodes, err := store.ListAllNodes(ctx)
			if err != nil {
				return nil, err
			}
			byID := make(map[string]db.NodeRecord, len(nodes))
			for _, n := range nodes {
				byID[n.ID] = n
			}
			out := make(map[string]MentionTargetInfo, len(ids))
			for _, id := range ids {
				n, ok := byID[id]
				if !ok {
					continue
				}
				out[id] = MentionTargetInfo{
					Type:      MentionTypeNode,
					ID:        n.ID,
					Label:     n.Name,
					DetailURL: "/nodes/" + n.ID,
					Context:   nodeMentionContext(n, byID),
				}
			}
			return out, nil
		},
		Search: func(ctx context.Context, query string, limit int) ([]MentionSearchResult, error) {
			if store == nil {
				return nil, nil
			}
			nodes, err := store.ListAllNodes(ctx)
			if err != nil {
				return nil, err
			}
			byID := make(map[string]db.NodeRecord, len(nodes))
			for _, n := range nodes {
				byID[n.ID] = n
			}
			q := strings.ToLower(strings.TrimSpace(query))
			results := make([]MentionSearchResult, 0, len(nodes))
			for _, n := range nodes {
				ctxText := nodeMentionContext(n, byID)
				if q != "" &&
					!strings.Contains(strings.ToLower(n.Name), q) &&
					!strings.Contains(strings.ToLower(n.NodeType), q) &&
					!strings.Contains(strings.ToLower(ctxText), q) {
					continue
				}
				results = append(results, MentionSearchResult{
					Type:      MentionTypeNode,
					ID:        n.ID,
					Label:     n.Name,
					DetailURL: "/nodes/" + n.ID,
					Context:   ctxText,
				})
			}
			return results, nil
		},
	}
}

func nodeMentionContext(n db.NodeRecord, byID map[string]db.NodeRecord) string {
	if n.ParentNodeID != nil {
		if parent, ok := byID[*n.ParentNodeID]; ok && parent.Name != "" {
			return parent.Name
		}
	}
	return n.NodeType
}

func newPageMentionable(repo db.WikiRepository) MentionableType {
	return MentionableType{
		TypeKey:     MentionTypePage,
		DisplayName: "Page",
		Resolve: func(ctx context.Context, ids []string) (map[string]MentionTargetInfo, error) {
			if repo == nil || len(ids) == 0 {
				return map[string]MentionTargetInfo{}, nil
			}
			all, err := repo.ListAllWikiPages(ctx)
			if err != nil {
				return nil, err
			}
			idx := buildPageIndex(all)
			out := make(map[string]MentionTargetInfo, len(ids))
			for _, id := range ids {
				rec, ok := idx.byID[id]
				if !ok {
					continue
				}
				pagePath := idx.pathOf(id)
				out[id] = MentionTargetInfo{
					Type:      MentionTypePage,
					ID:        rec.ID,
					Label:     rec.Title,
					DetailURL: "/wiki/" + pagePath,
					Context:   "/" + pagePath,
				}
			}
			return out, nil
		},
		Search: func(ctx context.Context, query string, limit int) ([]MentionSearchResult, error) {
			if repo == nil {
				return nil, nil
			}
			all, err := repo.ListAllWikiPages(ctx)
			if err != nil {
				return nil, err
			}
			idx := buildPageIndex(all)
			q := strings.ToLower(strings.TrimSpace(query))
			results := make([]MentionSearchResult, 0, len(all))
			for _, rec := range all {
				pagePath := idx.pathOf(rec.ID)
				ctxText := "/" + pagePath
				if q != "" &&
					!strings.Contains(strings.ToLower(rec.Title), q) &&
					!strings.Contains(strings.ToLower(rec.Slug), q) &&
					!strings.Contains(strings.ToLower(pagePath), q) {
					continue
				}
				results = append(results, MentionSearchResult{
					Type:      MentionTypePage,
					ID:        rec.ID,
					Label:     rec.Title,
					DetailURL: "/wiki/" + pagePath,
					Context:   ctxText,
				})
			}
			return results, nil
		},
	}
}
