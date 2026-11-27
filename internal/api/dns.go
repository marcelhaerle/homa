package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/inventory"
)

type listDNSZonesInput struct {
	Search   string `query:"search" doc:"Case-insensitive substring search by zone name, target ID, or notes"`
	TargetID string `query:"target_id" doc:"Filter DNS zones assigned to a specific target"`
	TagID    string `query:"tag_id" doc:"Filter DNS zones assigned a specific tag ID"`
	SortBy   string `query:"sort_by" default:"name" enum:"name,default_ttl,target_id,updated_at" doc:"Column to sort by"`
	SortDir  string `query:"sort_dir" default:"asc" enum:"asc,desc" doc:"Sort direction"`
	Page     int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize int    `query:"page_size" default:"25" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listDNSZonesOutput struct {
	Body inventory.DNSZoneListResult
}

type createDNSZoneBody struct {
	Name       string   `json:"name" required:"true" minLength:"1" maxLength:"253" doc:"Authoritative DNS zone name (e.g. homelab.local)"`
	DefaultTTL *int     `json:"default_ttl,omitempty" doc:"Default TTL in seconds (defaults to 300)"`
	TargetID   *string  `json:"target_id,omitempty" doc:"Optional DNS automation target identifier"`
	TagIDs     []string `json:"tag_ids,omitempty" doc:"Shared tag IDs to assign"`
	Notes      string   `json:"notes,omitempty" doc:"Markdown documentation notes"`
}

type createDNSZoneRequest struct {
	Body createDNSZoneBody
}

type updateDNSZoneBody struct {
	Name       *string   `json:"name,omitempty" minLength:"1" maxLength:"253" doc:"Updated DNS zone name"`
	DefaultTTL *int      `json:"default_ttl,omitempty" doc:"Updated default TTL in seconds"`
	TargetID   *string   `json:"target_id,omitempty" doc:"Updated target identifier, or empty string to clear"`
	TagIDs     *[]string `json:"tag_ids,omitempty" doc:"Complete replacement list of assigned tag IDs"`
	Notes      *string   `json:"notes,omitempty" doc:"Updated Markdown documentation notes"`
}

type updateDNSZoneRequest struct {
	ID   string `path:"id" doc:"DNS Zone ID"`
	Body updateDNSZoneBody
}

type dnsZoneIDInput struct {
	ID string `path:"id" doc:"DNS Zone ID"`
}

type dnsZoneOutput struct {
	Body inventory.DNSZone
}

type listDNSRecordsInput struct {
	ZoneID         string `query:"zone_id" doc:"Filter records by DNS zone ID"`
	RecordType     string `query:"record_type" enum:",A,AAAA,CNAME,TXT,SRV,MX,PTR,CAA,NS" doc:"Filter by DNS record type"`
	IPAllocationID string `query:"ip_allocation_id" doc:"Filter records linked directly or via a service to an IP allocation ID"`
	ServiceID      string `query:"service_id" doc:"Filter records linked to a specific service ID"`
	Managed        string `query:"managed" enum:",true,false" doc:"Filter by Homa managed ownership flag"`
	IPChanged      string `query:"ip_changed" enum:",true,false" doc:"Filter records whose dynamically linked IP changed"`
	Search         string `query:"search" doc:"Case-insensitive substring search by name, FQDN, zone, resolved value, service name, or notes"`
	SortBy         string `query:"sort_by" default:"name" enum:"name,fqdn,zone_name,record_type,resolved_value,ttl,managed,updated_at" doc:"Column to sort by"`
	SortDir        string `query:"sort_dir" default:"asc" enum:"asc,desc" doc:"Sort direction"`
	Page           int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize       int    `query:"page_size" default:"25" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listDNSRecordsOutput struct {
	Body inventory.DNSRecordListResult
}

type createDNSRecordBody struct {
	ZoneID         string  `json:"zone_id" required:"true" minLength:"1" doc:"Parent DNS zone ID"`
	RecordType     string  `json:"record_type" required:"true" enum:"A,AAAA,CNAME,TXT,SRV,MX,PTR,CAA,NS" doc:"DNS resource record type"`
	Name           string  `json:"name" required:"true" minLength:"1" maxLength:"253" doc:"Relative record name (@ for zone apex)"`
	Value          string  `json:"value,omitempty" doc:"Static record value (required when not linked to an IP allocation or service)"`
	IPAllocationID *string `json:"ip_allocation_id,omitempty" doc:"Optional dynamically linked IP Allocation ID (A/AAAA only)"`
	ServiceID      *string `json:"service_id,omitempty" doc:"Optional dynamically linked Service ID (A/AAAA only)"`
	TTL            *int    `json:"ttl,omitempty" doc:"Optional per-record TTL override in seconds"`
	Managed        *bool   `json:"managed,omitempty" doc:"Whether Homa manages this record (defaults to true)"`
	Notes          string  `json:"notes,omitempty" doc:"Optional record notes"`
}

type createDNSRecordRequest struct {
	Body createDNSRecordBody
}

type updateDNSRecordBody struct {
	RecordType     *string `json:"record_type,omitempty" enum:"A,AAAA,CNAME,TXT,SRV,MX,PTR,CAA,NS" doc:"Updated DNS record type"`
	Name           *string `json:"name,omitempty" minLength:"1" maxLength:"253" doc:"Updated relative record name"`
	Value          *string `json:"value,omitempty" doc:"Updated static record value"`
	IPAllocationID *string `json:"ip_allocation_id,omitempty" doc:"Updated linked IP Allocation ID, or empty string to unlink"`
	ServiceID      *string `json:"service_id,omitempty" doc:"Updated linked Service ID, or empty string to unlink"`
	TTL            *int    `json:"ttl,omitempty" doc:"Updated TTL override in seconds, or 0 to inherit zone default"`
	Managed        *bool   `json:"managed,omitempty" doc:"Updated managed ownership flag"`
	Notes          *string `json:"notes,omitempty" doc:"Updated record notes"`
}

type updateDNSRecordRequest struct {
	ID   string `path:"id" doc:"DNS Record ID"`
	Body updateDNSRecordBody
}

type dnsRecordIDInput struct {
	ID string `path:"id" doc:"DNS Record ID"`
}

type dnsRecordOutput struct {
	Body inventory.DNSRecord
}

func registerDNSRoutes(humaAPI huma.API, authSvc *auth.Service, invSvc *inventory.Service) {
	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-dns-zones",
		Method:      http.MethodGet,
		Path:        "/api/v1/dns/zones",
		Summary:     "List DNS zones",
		Description: "Returns a filtered, sorted, paginated list of DNS zones with record and impacted-record counts.",
		Tags:        []string{"DNS"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listDNSZonesInput) (*listDNSZonesOutput, error) {
		res, err := invSvc.ListDNSZones(ctx, inventory.ListDNSZonesInput{
			Search:   input.Search,
			TargetID: input.TargetID,
			TagID:    input.TagID,
			SortBy:   input.SortBy,
			SortDir:  input.SortDir,
			Page:     input.Page,
			PageSize: input.PageSize,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &listDNSZonesOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-dns-zone",
		Method:        http.MethodPost,
		Path:          "/api/v1/dns/zones",
		Summary:       "Create DNS zone",
		Description:   "Creates a new managed DNS zone with default TTL, optional target assignment, tags, and notes.",
		Tags:          []string{"DNS"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *createDNSZoneRequest) (*dnsZoneOutput, error) {
		zone, err := invSvc.CreateDNSZone(ctx, inventory.CreateDNSZoneInput{
			Name:       input.Body.Name,
			DefaultTTL: input.Body.DefaultTTL,
			TargetID:   input.Body.TargetID,
			TagIDs:     input.Body.TagIDs,
			Notes:      input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &dnsZoneOutput{Body: zone}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-dns-zone",
		Method:      http.MethodGet,
		Path:        "/api/v1/dns/zones/{id}",
		Summary:     "Get DNS zone detail",
		Description: "Returns DNS zone metadata, record counts, impacted record count, tags, and Markdown notes.",
		Tags:        []string{"DNS"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *dnsZoneIDInput) (*dnsZoneOutput, error) {
		zone, err := invSvc.GetDNSZone(ctx, input.ID)
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &dnsZoneOutput{Body: zone}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-dns-zone",
		Method:      http.MethodPatch,
		Path:        "/api/v1/dns/zones/{id}",
		Summary:     "Update DNS zone",
		Description: "Updates DNS zone name, default TTL, target assignment, tags, or Markdown notes.",
		Tags:        []string{"DNS"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *updateDNSZoneRequest) (*dnsZoneOutput, error) {
		zone, err := invSvc.UpdateDNSZone(ctx, input.ID, inventory.UpdateDNSZoneInput{
			Name:       input.Body.Name,
			DefaultTTL: input.Body.DefaultTTL,
			TargetID:   input.Body.TargetID,
			TagIDs:     input.Body.TagIDs,
			Notes:      input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &dnsZoneOutput{Body: zone}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-dns-zone",
		Method:        http.MethodDelete,
		Path:          "/api/v1/dns/zones/{id}",
		Summary:       "Delete DNS zone",
		Description:   "Deletes a DNS zone along with all of its DNS records and tag assignments.",
		Tags:          []string{"DNS"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *dnsZoneIDInput) (*struct{}, error) {
		if err := invSvc.DeleteDNSZone(ctx, input.ID); err != nil {
			return nil, mapInventoryError(err)
		}
		return nil, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-dns-records",
		Method:      http.MethodGet,
		Path:        "/api/v1/dns/records",
		Summary:     "List DNS records",
		Description: "Returns a filtered, sorted, paginated list of DNS records with dynamically resolved values and IP-change status.",
		Tags:        []string{"DNS"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listDNSRecordsInput) (*listDNSRecordsOutput, error) {
		managed, err := parseOptionalBoolQuery(input.Managed)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid managed query parameter")
		}
		ipChanged, err := parseOptionalBoolQuery(input.IPChanged)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid ip_changed query parameter")
		}
		res, err := invSvc.ListDNSRecords(ctx, inventory.ListDNSRecordsInput{
			ZoneID:         input.ZoneID,
			RecordType:     input.RecordType,
			IPAllocationID: input.IPAllocationID,
			ServiceID:      input.ServiceID,
			Managed:        managed,
			IPChanged:      ipChanged,
			Search:         input.Search,
			SortBy:         input.SortBy,
			SortDir:        input.SortDir,
			Page:           input.Page,
			PageSize:       input.PageSize,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &listDNSRecordsOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-dns-record",
		Method:        http.MethodPost,
		Path:          "/api/v1/dns/records",
		Summary:       "Create DNS record",
		Description:   "Creates a static or dynamically IP/Service-linked DNS record with strict record value and address-family validation.",
		Tags:          []string{"DNS"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *createDNSRecordRequest) (*dnsRecordOutput, error) {
		rec, err := invSvc.CreateDNSRecord(ctx, inventory.CreateDNSRecordInput{
			ZoneID:         input.Body.ZoneID,
			RecordType:     input.Body.RecordType,
			Name:           input.Body.Name,
			Value:          input.Body.Value,
			IPAllocationID: input.Body.IPAllocationID,
			ServiceID:      input.Body.ServiceID,
			TTL:            input.Body.TTL,
			Managed:        input.Body.Managed,
			Notes:          input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &dnsRecordOutput{Body: rec}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-dns-record",
		Method:      http.MethodGet,
		Path:        "/api/v1/dns/records/{id}",
		Summary:     "Get DNS record",
		Description: "Returns a single DNS record with live dynamically resolved value and IP-change status.",
		Tags:        []string{"DNS"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *dnsRecordIDInput) (*dnsRecordOutput, error) {
		rec, err := invSvc.GetDNSRecord(ctx, input.ID)
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &dnsRecordOutput{Body: rec}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-dns-record",
		Method:      http.MethodPatch,
		Path:        "/api/v1/dns/records/{id}",
		Summary:     "Update DNS record",
		Description: "Updates a DNS record's type, name, static value or dynamic link, TTL override, managed flag, or notes.",
		Tags:        []string{"DNS"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *updateDNSRecordRequest) (*dnsRecordOutput, error) {
		rec, err := invSvc.UpdateDNSRecord(ctx, input.ID, inventory.UpdateDNSRecordInput{
			RecordType:     input.Body.RecordType,
			Name:           input.Body.Name,
			Value:          input.Body.Value,
			IPAllocationID: input.Body.IPAllocationID,
			ServiceID:      input.Body.ServiceID,
			TTL:            input.Body.TTL,
			Managed:        input.Body.Managed,
			Notes:          input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &dnsRecordOutput{Body: rec}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "acknowledge-dns-record",
		Method:      http.MethodPost,
		Path:        "/api/v1/dns/records/{id}/acknowledge",
		Summary:     "Acknowledge DNS record IP change",
		Description: "Updates the DNS record's acknowledged snapshot to its current dynamically resolved IP address, clearing the IP-changed highlight.",
		Tags:        []string{"DNS"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *dnsRecordIDInput) (*dnsRecordOutput, error) {
		rec, err := invSvc.AcknowledgeDNSRecord(ctx, input.ID)
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &dnsRecordOutput{Body: rec}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-dns-record",
		Method:        http.MethodDelete,
		Path:          "/api/v1/dns/records/{id}",
		Summary:       "Delete DNS record",
		Description:   "Deletes a DNS record from its parent zone.",
		Tags:          []string{"DNS"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *dnsRecordIDInput) (*struct{}, error) {
		if err := invSvc.DeleteDNSRecord(ctx, input.ID); err != nil {
			return nil, mapInventoryError(err)
		}
		return nil, nil
	})
}

func parseOptionalBoolQuery(raw string) (*bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	v, err := strconv.ParseBool(trimmed)
	if err != nil {
		return nil, err
	}
	return &v, nil
}
