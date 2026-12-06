package wiki

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"homa/internal/db"
	"homa/internal/inventory"
)

const (
	// MentionTypeSubnet is the mentionable type key for Inventory Subnets.
	MentionTypeSubnet = string(inventory.EntityTypeSubnet)
	// MentionTypeIP is the mentionable type key for Inventory IP Allocations.
	MentionTypeIP = string(inventory.EntityTypeIP)
	// MentionTypeService is the mentionable type key for Inventory Services.
	MentionTypeService = string(inventory.EntityTypeService)
	// MentionTypeDNSZone is the mentionable type key for Inventory DNS Zones.
	MentionTypeDNSZone = string(inventory.EntityTypeDNSZone)
	// MentionTypeDNSRecord is the mentionable type key for Inventory DNS Records.
	MentionTypeDNSRecord = string(inventory.EntityTypeDNSRecord)
	// MentionTypeProxyRoute is the mentionable type key for Reverse Proxy Routes.
	MentionTypeProxyRoute = string(inventory.EntityTypeProxyRoute)
	// MentionTypeAutomationTarget is the mentionable type key for Automation Targets.
	MentionTypeAutomationTarget = string(inventory.EntityTypeAutomationTarget)
	// MentionTypeCheck is the mentionable type key for Monitoring Checks.
	MentionTypeCheck = string(inventory.EntityTypeCheck)
)

// AllEntityMentionables returns MentionableType registrations for every Entity type
// tracked by Homa.
func AllEntityMentionables(invStore InventoryMentionStore, autoStore AutomationTargetMentionStore, checkStore CheckMentionStore) []MentionableType {
	return []MentionableType{
		NewNodeMentionable(invStore),
		NewSubnetMentionable(invStore),
		NewIPAllocationMentionable(invStore),
		NewServiceMentionable(invStore),
		NewDNSZoneMentionable(invStore),
		NewDNSRecordMentionable(invStore),
		NewProxyRouteMentionable(invStore),
		NewAutomationTargetMentionable(autoStore),
		NewCheckMentionable(checkStore),
	}
}

type mentionEntry struct {
	info         MentionTargetInfo
	searchFields []string
}

// newLoadedMentionable builds a MentionableType whose Resolve and Search share one loader.
func newLoadedMentionable(
	typeKey, displayName string,
	load func(ctx context.Context) ([]mentionEntry, error),
) MentionableType {
	return MentionableType{
		TypeKey:     typeKey,
		DisplayName: displayName,
		Resolve: func(ctx context.Context, ids []string) (map[string]MentionTargetInfo, error) {
			if len(ids) == 0 {
				return map[string]MentionTargetInfo{}, nil
			}
			entries, err := load(ctx)
			if err != nil {
				return nil, err
			}
			byID := make(map[string]MentionTargetInfo, len(entries))
			for _, e := range entries {
				byID[e.info.ID] = e.info
			}
			out := make(map[string]MentionTargetInfo, len(ids))
			for _, id := range ids {
				if info, ok := byID[id]; ok {
					out[id] = info
				}
			}
			return out, nil
		},
		Search: func(ctx context.Context, query string, _ int) ([]MentionSearchResult, error) {
			entries, err := load(ctx)
			if err != nil {
				return nil, err
			}
			q := strings.ToLower(strings.TrimSpace(query))
			results := make([]MentionSearchResult, 0, len(entries))
			for _, e := range entries {
				if q != "" && !matchesAny(q, e.info.Label, e.info.Context) && !matchesAny(q, e.searchFields...) {
					continue
				}
				results = append(results, MentionSearchResult{
					Type:      typeKey,
					ID:        e.info.ID,
					Label:     e.info.Label,
					DetailURL: e.info.DetailURL,
					Context:   e.info.Context,
				})
			}
			return results, nil
		},
	}
}

// NewSubnetMentionable builds the MentionableType registration for Inventory Subnets.
func NewSubnetMentionable(store InventoryMentionStore) MentionableType {
	return newLoadedMentionable(MentionTypeSubnet, "Subnet", func(ctx context.Context) ([]mentionEntry, error) {
		if store == nil {
			return nil, nil
		}
		subnets, err := store.ListAllSubnets(ctx)
		if err != nil {
			return nil, err
		}
		entries := make([]mentionEntry, 0, len(subnets))
		for _, sub := range subnets {
			entries = append(entries, mentionEntry{
				info: MentionTargetInfo{
					Type:      MentionTypeSubnet,
					ID:        sub.ID,
					Label:     subnetMentionLabel(sub),
					DetailURL: "/networks/" + sub.ID,
					Context:   subnetMentionContext(sub),
				},
				searchFields: []string{sub.CIDR, sub.Gateway, sub.Description},
			})
		}
		return entries, nil
	})
}

func subnetMentionLabel(sub db.SubnetRecord) string {
	if strings.TrimSpace(sub.Name) != "" {
		return sub.Name
	}
	return sub.CIDR
}

func subnetMentionContext(sub db.SubnetRecord) string {
	if sub.VLANID != nil {
		return fmt.Sprintf("%s · VLAN %d", sub.CIDR, *sub.VLANID)
	}
	return sub.CIDR
}

// NewIPAllocationMentionable builds the MentionableType registration for IP Allocations.
func NewIPAllocationMentionable(store InventoryMentionStore) MentionableType {
	return newLoadedMentionable(MentionTypeIP, "IP Allocation", func(ctx context.Context) ([]mentionEntry, error) {
		if store == nil {
			return nil, nil
		}
		allocs, err := store.ListAllIPAllocations(ctx)
		if err != nil {
			return nil, err
		}
		subnets, err := store.ListAllSubnets(ctx)
		if err != nil {
			return nil, err
		}
		nodes, err := store.ListAllNodes(ctx)
		if err != nil {
			return nil, err
		}
		subnetByID := make(map[string]db.SubnetRecord, len(subnets))
		for _, sub := range subnets {
			subnetByID[sub.ID] = sub
		}
		nodeNameByID := make(map[string]string, len(nodes))
		for _, n := range nodes {
			nodeNameByID[n.ID] = n.Name
		}
		entries := make([]mentionEntry, 0, len(allocs))
		for _, a := range allocs {
			sub := subnetByID[a.SubnetID]
			nodeName := ""
			if a.NodeID != nil {
				nodeName = nodeNameByID[*a.NodeID]
			}
			entries = append(entries, mentionEntry{
				info: MentionTargetInfo{
					Type:      MentionTypeIP,
					ID:        a.ID,
					Label:     ipAllocationMentionLabel(a, sub),
					DetailURL: "/ip-allocations/" + a.ID,
					Context:   ipAllocationMentionContext(a, sub, nodeName),
				},
				searchFields: []string{a.Address, a.MACAddress, sub.Name, sub.CIDR, nodeName},
			})
		}
		return entries, nil
	})
}

func ipAllocationMentionLabel(a db.IPAllocationRecord, sub db.SubnetRecord) string {
	if strings.TrimSpace(sub.Name) != "" {
		return fmt.Sprintf("%s (%s)", a.Address, sub.Name)
	}
	if strings.TrimSpace(sub.CIDR) != "" {
		return fmt.Sprintf("%s (%s)", a.Address, sub.CIDR)
	}
	return a.Address
}

func ipAllocationMentionContext(a db.IPAllocationRecord, sub db.SubnetRecord, nodeName string) string {
	parts := make([]string, 0, 2)
	if nodeName != "" {
		parts = append(parts, nodeName)
	}
	if sub.CIDR != "" {
		parts = append(parts, sub.CIDR)
	}
	if len(parts) > 0 {
		return strings.Join(parts, " · ")
	}
	return a.AllocationType
}

// NewServiceMentionable builds the MentionableType registration for Inventory Services.
func NewServiceMentionable(store InventoryMentionStore) MentionableType {
	return newLoadedMentionable(MentionTypeService, "Service", func(ctx context.Context) ([]mentionEntry, error) {
		if store == nil {
			return nil, nil
		}
		services, err := store.ListAllServices(ctx)
		if err != nil {
			return nil, err
		}
		nodes, err := store.ListAllNodes(ctx)
		if err != nil {
			return nil, err
		}
		nodeNameByID := make(map[string]string, len(nodes))
		for _, n := range nodes {
			nodeNameByID[n.ID] = n.Name
		}
		entries := make([]mentionEntry, 0, len(services))
		for _, svc := range services {
			nodeName := nodeNameByID[svc.NodeID]
			portStr := ""
			if svc.Port != nil {
				portStr = strconv.Itoa(*svc.Port)
			}
			entries = append(entries, mentionEntry{
				info: MentionTargetInfo{
					Type:      MentionTypeService,
					ID:        svc.ID,
					Label:     serviceMentionLabel(svc, nodeName),
					DetailURL: "/services/" + svc.ID,
					Context:   serviceMentionContext(svc),
				},
				searchFields: []string{svc.Name, nodeName, svc.AppType, svc.URL, svc.Protocol, portStr},
			})
		}
		return entries, nil
	})
}

func serviceMentionLabel(svc db.ServiceRecord, nodeName string) string {
	if strings.TrimSpace(nodeName) != "" {
		return fmt.Sprintf("%s / %s", nodeName, svc.Name)
	}
	return svc.Name
}

func serviceMentionContext(svc db.ServiceRecord) string {
	parts := make([]string, 0, 2)
	if svc.Port != nil {
		if svc.Protocol != "" {
			parts = append(parts, fmt.Sprintf("%s/%d", svc.Protocol, *svc.Port))
		} else {
			parts = append(parts, strconv.Itoa(*svc.Port))
		}
	} else if svc.Protocol != "" {
		parts = append(parts, svc.Protocol)
	}
	if strings.TrimSpace(svc.AppType) != "" {
		parts = append(parts, svc.AppType)
	}
	return strings.Join(parts, " · ")
}

// NewDNSZoneMentionable builds the MentionableType registration for Inventory DNS Zones.
func NewDNSZoneMentionable(store InventoryMentionStore) MentionableType {
	return newLoadedMentionable(MentionTypeDNSZone, "DNS Zone", func(ctx context.Context) ([]mentionEntry, error) {
		if store == nil {
			return nil, nil
		}
		zones, err := store.ListAllDNSZones(ctx)
		if err != nil {
			return nil, err
		}
		entries := make([]mentionEntry, 0, len(zones))
		for _, z := range zones {
			entries = append(entries, mentionEntry{
				info: MentionTargetInfo{
					Type:      MentionTypeDNSZone,
					ID:        z.ID,
					Label:     z.Name,
					DetailURL: "/dns/" + z.ID,
					Context:   dnsZoneMentionContext(z),
				},
			})
		}
		return entries, nil
	})
}

func dnsZoneMentionContext(z db.DNSZoneRecord) string {
	if z.TargetID != nil && strings.TrimSpace(*z.TargetID) != "" {
		return *z.TargetID
	}
	return fmt.Sprintf("TTL %ds", z.DefaultTTL)
}

// NewDNSRecordMentionable builds the MentionableType registration for Inventory DNS Records.
func NewDNSRecordMentionable(store InventoryMentionStore) MentionableType {
	return newLoadedMentionable(MentionTypeDNSRecord, "DNS Record", func(ctx context.Context) ([]mentionEntry, error) {
		if store == nil {
			return nil, nil
		}
		records, err := store.ListAllDNSRecords(ctx)
		if err != nil {
			return nil, err
		}
		zones, err := store.ListAllDNSZones(ctx)
		if err != nil {
			return nil, err
		}
		allocs, err := store.ListAllIPAllocations(ctx)
		if err != nil {
			return nil, err
		}
		zoneByID := make(map[string]db.DNSZoneRecord, len(zones))
		for _, z := range zones {
			zoneByID[z.ID] = z
		}
		allocAddrByID := make(map[string]string, len(allocs))
		for _, a := range allocs {
			allocAddrByID[a.ID] = a.Address
		}
		entries := make([]mentionEntry, 0, len(records))
		for _, rec := range records {
			zone := zoneByID[rec.ZoneID]
			entries = append(entries, mentionEntry{
				info: MentionTargetInfo{
					Type:      MentionTypeDNSRecord,
					ID:        rec.ID,
					Label:     dnsRecordMentionLabel(rec, zone),
					DetailURL: dnsRecordDetailURL(rec.ID),
					Context:   dnsRecordMentionContext(rec, zone, allocAddrByID),
				},
				searchFields: []string{rec.Name, rec.RecordType, zone.Name, rec.Value, rec.LastResolvedValue},
			})
		}
		return entries, nil
	})
}

func dnsRecordDetailURL(recordID string) string {
	return "/dns?tab=records&record=" + url.QueryEscape(recordID)
}

func dnsRecordFQDN(rec db.DNSRecordRow, zone db.DNSZoneRecord) string {
	name := strings.TrimSpace(rec.Name)
	zoneName := strings.TrimSpace(zone.Name)
	if name == "" || name == "@" {
		if zoneName != "" {
			return zoneName
		}
		return "@"
	}
	if zoneName != "" {
		return name + "." + zoneName
	}
	return name
}

func dnsRecordMentionLabel(rec db.DNSRecordRow, zone db.DNSZoneRecord) string {
	return fmt.Sprintf("%s %s", rec.RecordType, dnsRecordFQDN(rec, zone))
}

func dnsRecordMentionContext(rec db.DNSRecordRow, zone db.DNSZoneRecord, allocAddrByID map[string]string) string {
	if rec.IPAllocationID != nil {
		if addr, ok := allocAddrByID[*rec.IPAllocationID]; ok && addr != "" {
			return addr
		}
	}
	if strings.TrimSpace(rec.LastResolvedValue) != "" {
		return rec.LastResolvedValue
	}
	if strings.TrimSpace(rec.Value) != "" {
		return rec.Value
	}
	return zone.Name
}

// NewProxyRouteMentionable builds the MentionableType registration for Reverse Proxy Routes.
func NewProxyRouteMentionable(store InventoryMentionStore) MentionableType {
	return newLoadedMentionable(MentionTypeProxyRoute, "Proxy Route", func(ctx context.Context) ([]mentionEntry, error) {
		if store == nil {
			return nil, nil
		}
		routes, err := store.ListAllReverseProxyRoutes(ctx)
		if err != nil {
			return nil, err
		}
		services, err := store.ListAllServices(ctx)
		if err != nil {
			return nil, err
		}
		serviceNameByID := make(map[string]string, len(services))
		for _, svc := range services {
			serviceNameByID[svc.ID] = svc.Name
		}
		entries := make([]mentionEntry, 0, len(routes))
		for _, r := range routes {
			svcName := ""
			if r.ServiceID != nil {
				svcName = serviceNameByID[*r.ServiceID]
			}
			targetStr := ""
			if r.TargetID != nil {
				targetStr = *r.TargetID
			}
			entries = append(entries, mentionEntry{
				info: MentionTargetInfo{
					Type:      MentionTypeProxyRoute,
					ID:        r.ID,
					Label:     r.Hostname,
					DetailURL: proxyRouteDetailURL(r.ID),
					Context:   proxyRouteMentionContext(r, svcName),
				},
				searchFields: []string{r.UpstreamURL, svcName, targetStr, r.TLSMode},
			})
		}
		return entries, nil
	})
}

func proxyRouteDetailURL(routeID string) string {
	return "/proxy-routes?route=" + url.QueryEscape(routeID)
}

func proxyRouteMentionContext(r db.ReverseProxyRouteRecord, serviceName string) string {
	parts := make([]string, 0, 2)
	if serviceName != "" {
		parts = append(parts, serviceName)
	} else if strings.TrimSpace(r.UpstreamURL) != "" {
		parts = append(parts, r.UpstreamURL)
	}
	if r.TargetID != nil && strings.TrimSpace(*r.TargetID) != "" {
		parts = append(parts, *r.TargetID)
	}
	if len(parts) > 0 {
		return strings.Join(parts, " · ")
	}
	return r.TLSMode
}

// NewAutomationTargetMentionable builds the MentionableType registration for Automation Targets.
func NewAutomationTargetMentionable(store AutomationTargetMentionStore) MentionableType {
	return newLoadedMentionable(MentionTypeAutomationTarget, "Automation Target", func(ctx context.Context) ([]mentionEntry, error) {
		if store == nil {
			return nil, nil
		}
		targets, err := store.ListAllTargets(ctx)
		if err != nil {
			return nil, err
		}
		entries := make([]mentionEntry, 0, len(targets))
		for _, t := range targets {
			entries = append(entries, mentionEntry{
				info: MentionTargetInfo{
					Type:      MentionTypeAutomationTarget,
					ID:        t.ID,
					Label:     t.Name,
					DetailURL: automationTargetDetailURL(t.ID),
					Context:   t.ProviderType,
				},
			})
		}
		return entries, nil
	})
}

func automationTargetDetailURL(targetID string) string {
	return "/targets?target=" + url.QueryEscape(targetID)
}

// NewCheckMentionable builds the MentionableType registration for Monitoring Checks.
func NewCheckMentionable(store CheckMentionStore) MentionableType {
	return newLoadedMentionable(MentionTypeCheck, "Check", func(ctx context.Context) ([]mentionEntry, error) {
		if store == nil {
			return nil, nil
		}
		list, err := store.ListAllChecks(ctx)
		if err != nil {
			return nil, err
		}
		entries := make([]mentionEntry, 0, len(list))
		for _, chk := range list {
			entries = append(entries, mentionEntry{
				info: MentionTargetInfo{
					Type:      MentionTypeCheck,
					ID:        chk.ID,
					Label:     chk.Name,
					DetailURL: "/checks/" + chk.ID,
					Context:   strings.ToUpper(chk.Type) + " · " + chk.Target,
				},
				searchFields: []string{chk.Target, chk.Type, chk.Health},
			})
		}
		return entries, nil
	})
}

func matchesAny(q string, candidates ...string) bool {
	for _, c := range candidates {
		if c != "" && strings.Contains(strings.ToLower(c), q) {
			return true
		}
	}
	return false
}
