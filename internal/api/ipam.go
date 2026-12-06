package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/inventory"
)

type listSubnetsInput struct {
	Search    string `query:"search" doc:"Case-insensitive substring match against subnet name, CIDR, gateway, description, or notes"`
	IPVersion int    `query:"ip_version" doc:"Optional IP version filter (4 or 6)"`
	VLANID    int    `query:"vlan_id" doc:"Optional VLAN ID filter (1-4094)"`
	TagID     string `query:"tag_id" doc:"Filter subnets assigned a specific tag ID"`
	SortBy    string `query:"sort_by" default:"name" enum:"name,cidr,vlan_id,ip_version,updated_at" doc:"Column to sort by"`
	SortDir   string `query:"sort_dir" default:"asc" enum:"asc,desc" doc:"Sort direction"`
	Page      int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize  int    `query:"page_size" default:"25" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listSubnetsOutput struct {
	Body inventory.SubnetListResult
}

type createSubnetBody struct {
	Name          string   `json:"name" required:"true" minLength:"1" maxLength:"120" doc:"Network or subnet name"`
	VLANID        *int     `json:"vlan_id,omitempty" doc:"Optional IEEE 802.1Q VLAN ID (1-4094)"`
	CIDR          string   `json:"cidr" required:"true" minLength:"3" maxLength:"64" doc:"IPv4 or IPv6 CIDR prefix (e.g. 10.0.10.0/24 or fd00:10::/64)"`
	Gateway       string   `json:"gateway,omitempty" doc:"Optional gateway IP address within the subnet"`
	DHCPStart     string   `json:"dhcp_start,omitempty" doc:"Optional DHCP pool start IP address"`
	DHCPEnd       string   `json:"dhcp_end,omitempty" doc:"Optional DHCP pool end IP address"`
	CountDHCPPool bool     `json:"count_dhcp_pool,omitempty" doc:"Count the configured DHCP pool as occupied in utilization metrics"`
	Description   string   `json:"description,omitempty" doc:"Short network description"`
	TagIDs        []string `json:"tag_ids,omitempty" doc:"Shared tag IDs to assign"`
	Notes         string   `json:"notes,omitempty" doc:"Markdown documentation notes"`
}

type createSubnetRequest struct {
	Body createSubnetBody
}

type updateSubnetBody struct {
	Name          *string   `json:"name,omitempty" minLength:"1" maxLength:"120" doc:"Updated subnet name"`
	VLANID        *int      `json:"vlan_id,omitempty" doc:"Updated VLAN ID (1-4094), or 0 to clear VLAN"`
	CIDR          *string   `json:"cidr,omitempty" minLength:"3" maxLength:"64" doc:"Updated IPv4 or IPv6 CIDR prefix"`
	Gateway       *string   `json:"gateway,omitempty" doc:"Updated gateway IP address, or empty string to clear"`
	DHCPStart     *string   `json:"dhcp_start,omitempty" doc:"Updated DHCP pool start IP, or empty string to clear"`
	DHCPEnd       *string   `json:"dhcp_end,omitempty" doc:"Updated DHCP pool end IP, or empty string to clear"`
	CountDHCPPool *bool     `json:"count_dhcp_pool,omitempty" doc:"Whether to count the configured DHCP pool as occupied in utilization metrics"`
	Description   *string   `json:"description,omitempty" doc:"Updated description"`
	TagIDs        *[]string `json:"tag_ids,omitempty" doc:"Complete replacement list of assigned tag IDs"`
	Notes         *string   `json:"notes,omitempty" doc:"Updated Markdown documentation notes"`
}

type updateSubnetRequest struct {
	ID   string `path:"id" doc:"Subnet ID"`
	Body updateSubnetBody
}

type subnetIDInput struct {
	ID string `path:"id" doc:"Subnet ID"`
}

type subnetOutput struct {
	Body inventory.Subnet
}

type nextAvailableIPOutput struct {
	Body inventory.NextAvailableIP
}

type listIPAllocationsInput struct {
	SubnetID       string `query:"subnet_id" doc:"Filter IP allocations by subnet ID"`
	NodeID         string `query:"node_id" doc:"Filter IP allocations by linked node ID"`
	Status         string `query:"status" enum:",active,reserved,deprecated,offline" doc:"Filter by operational status"`
	AllocationType string `query:"allocation_type" enum:",static,dhcp,reserved,vip" doc:"Filter by allocation type"`
	Search         string `query:"search" doc:"Case-insensitive substring search by IP address, MAC address, node name, or notes"`
	SortBy         string `query:"sort_by" default:"address" enum:"address,allocation_type,status,mac_address,updated_at" doc:"Column to sort by"`
	SortDir        string `query:"sort_dir" default:"asc" enum:"asc,desc" doc:"Sort direction"`
	Page           int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize       int    `query:"page_size" default:"25" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listIPAllocationsOutput struct {
	Body inventory.IPAllocationListResult
}

type createIPAllocationBody struct {
	SubnetID       string  `json:"subnet_id" required:"true" minLength:"1" doc:"Parent subnet ID"`
	Address        string  `json:"address" required:"true" minLength:"2" maxLength:"64" doc:"IPv4 or IPv6 address inside the subnet"`
	MACAddress     string  `json:"mac_address,omitempty" doc:"Optional MAC address (normalized to aa:bb:cc:dd:ee:ff)"`
	AllocationType string  `json:"allocation_type,omitempty" enum:"static,dhcp,reserved,vip" doc:"Allocation type (defaults to static)"`
	Status         string  `json:"status,omitempty" enum:"active,reserved,deprecated,offline" doc:"Operational status (defaults to active)"`
	NodeID         *string `json:"node_id,omitempty" doc:"Optional linked Node ID"`
	Notes          string  `json:"notes,omitempty" doc:"Optional allocation notes"`
}

type createIPAllocationRequest struct {
	Body createIPAllocationBody
}

type updateIPAllocationBody struct {
	Address        *string `json:"address,omitempty" minLength:"2" maxLength:"64" doc:"Updated IPv4 or IPv6 address within the subnet"`
	MACAddress     *string `json:"mac_address,omitempty" doc:"Updated MAC address, or empty string to clear"`
	AllocationType *string `json:"allocation_type,omitempty" enum:"static,dhcp,reserved,vip" doc:"Updated allocation type"`
	Status         *string `json:"status,omitempty" enum:"active,reserved,deprecated,offline" doc:"Updated operational status"`
	NodeID         *string `json:"node_id,omitempty" doc:"Linked Node ID, or empty string to unlink"`
	Notes          *string `json:"notes,omitempty" doc:"Updated allocation notes"`
}

type updateIPAllocationRequest struct {
	ID   string `path:"id" doc:"IP allocation ID"`
	Body updateIPAllocationBody
}

type ipAllocationIDInput struct {
	ID string `path:"id" doc:"IP allocation ID"`
}

type ipAllocationOutput struct {
	Body inventory.IPAllocation
}

func registerIPAMRoutes(humaAPI huma.API, authSvc *auth.Service, invSvc *inventory.Service) {
	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-subnets",
		Method:      http.MethodGet,
		Path:        "/api/v1/subnets",
		Summary:     "List subnets",
		Description: "Returns a filtered, sorted, paginated list of networks/subnets with live IPAM utilization metrics.",
		Tags:        []string{"Networks & IPAM"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listSubnetsInput) (*listSubnetsOutput, error) {
		var vlanID *int
		if input.VLANID != 0 {
			v := input.VLANID
			vlanID = &v
		}
		res, err := invSvc.ListSubnets(ctx, inventory.ListSubnetsInput{
			Search:    input.Search,
			IPVersion: input.IPVersion,
			VLANID:    vlanID,
			TagID:     input.TagID,
			SortBy:    input.SortBy,
			SortDir:   input.SortDir,
			Page:      input.Page,
			PageSize:  input.PageSize,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &listSubnetsOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-subnet",
		Method:        http.MethodPost,
		Path:          "/api/v1/subnets",
		Summary:       "Create subnet",
		Description:   "Creates a new IPv4 or IPv6 subnet with CIDR validation, gateway/DHCP containment checks, and VLAN overlap detection.",
		Tags:          []string{"Networks & IPAM"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *createSubnetRequest) (*subnetOutput, error) {
		sub, err := invSvc.CreateSubnet(ctx, inventory.CreateSubnetInput{
			Name:          input.Body.Name,
			VLANID:        input.Body.VLANID,
			CIDR:          input.Body.CIDR,
			Gateway:       input.Body.Gateway,
			DHCPStart:     input.Body.DHCPStart,
			DHCPEnd:       input.Body.DHCPEnd,
			CountDHCPPool: input.Body.CountDHCPPool,
			Description:   input.Body.Description,
			TagIDs:        input.Body.TagIDs,
			Notes:         input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &subnetOutput{Body: sub}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-subnet",
		Method:      http.MethodGet,
		Path:        "/api/v1/subnets/{id}",
		Summary:     "Get subnet detail",
		Description: "Returns subnet metadata, DHCP bounds, tags, Markdown notes, and real-time utilization summary.",
		Tags:        []string{"Networks & IPAM"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *subnetIDInput) (*subnetOutput, error) {
		sub, err := invSvc.GetSubnet(ctx, input.ID)
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &subnetOutput{Body: sub}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-subnet",
		Method:      http.MethodPatch,
		Path:        "/api/v1/subnets/{id}",
		Summary:     "Update subnet",
		Description: "Updates subnet fields while validating CIDR syntax, gateway/DHCP containment, VLAN overlap rules, and existing allocations.",
		Tags:        []string{"Networks & IPAM"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *updateSubnetRequest) (*subnetOutput, error) {
		sub, err := invSvc.UpdateSubnet(ctx, input.ID, inventory.UpdateSubnetInput{
			Name:          input.Body.Name,
			VLANID:        input.Body.VLANID,
			CIDR:          input.Body.CIDR,
			Gateway:       input.Body.Gateway,
			DHCPStart:     input.Body.DHCPStart,
			DHCPEnd:       input.Body.DHCPEnd,
			CountDHCPPool: input.Body.CountDHCPPool,
			Description:   input.Body.Description,
			TagIDs:        input.Body.TagIDs,
			Notes:         input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &subnetOutput{Body: sub}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-subnet",
		Method:        http.MethodDelete,
		Path:          "/api/v1/subnets/{id}",
		Summary:       "Delete subnet",
		Description:   "Deletes a subnet and cascades deletion of its IP allocations.",
		Tags:          []string{"Networks & IPAM"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *subnetIDInput) (*struct{}, error) {
		if err := invSvc.DeleteSubnet(ctx, input.ID); err != nil {
			return nil, mapInventoryError(err)
		}
		return nil, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-subnet-next-ip",
		Method:      http.MethodGet,
		Path:        "/api/v1/subnets/{id}/next-ip",
		Summary:     "Suggest next available IP",
		Description: "Returns the first unallocated usable IP address in the subnet, skipping network, broadcast, gateway, and allocated addresses.",
		Tags:        []string{"Networks & IPAM"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *subnetIDInput) (*nextAvailableIPOutput, error) {
		next, err := invSvc.GetNextAvailableIP(ctx, input.ID)
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &nextAvailableIPOutput{Body: next}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-ip-allocations",
		Method:      http.MethodGet,
		Path:        "/api/v1/ip-allocations",
		Summary:     "List IP allocations",
		Description: "Returns a filtered, sorted, paginated list of IPAM allocations across subnets.",
		Tags:        []string{"Networks & IPAM"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listIPAllocationsInput) (*listIPAllocationsOutput, error) {
		res, err := invSvc.ListIPAllocations(ctx, inventory.ListIPAllocationsInput{
			SubnetID:       input.SubnetID,
			NodeID:         input.NodeID,
			Status:         input.Status,
			AllocationType: input.AllocationType,
			Search:         input.Search,
			SortBy:         input.SortBy,
			SortDir:        input.SortDir,
			Page:           input.Page,
			PageSize:       input.PageSize,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &listIPAllocationsOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-ip-allocation",
		Method:        http.MethodPost,
		Path:          "/api/v1/ip-allocations",
		Summary:       "Create IP allocation",
		Description:   "Allocates an IPv4 or IPv6 address inside a subnet with containment, uniqueness, MAC, and Node validation.",
		Tags:          []string{"Networks & IPAM"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *createIPAllocationRequest) (*ipAllocationOutput, error) {
		alloc, err := invSvc.CreateIPAllocation(ctx, inventory.CreateIPAllocationInput{
			SubnetID:       input.Body.SubnetID,
			Address:        input.Body.Address,
			MACAddress:     input.Body.MACAddress,
			AllocationType: input.Body.AllocationType,
			Status:         input.Body.Status,
			NodeID:         input.Body.NodeID,
			Notes:          input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &ipAllocationOutput{Body: alloc}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-ip-allocation",
		Method:      http.MethodGet,
		Path:        "/api/v1/ip-allocations/{id}",
		Summary:     "Get IP allocation",
		Description: "Returns details for a single IP allocation.",
		Tags:        []string{"Networks & IPAM"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *ipAllocationIDInput) (*ipAllocationOutput, error) {
		alloc, err := invSvc.GetIPAllocation(ctx, input.ID)
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &ipAllocationOutput{Body: alloc}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-ip-allocation",
		Method:      http.MethodPatch,
		Path:        "/api/v1/ip-allocations/{id}",
		Summary:     "Update IP allocation",
		Description: "Updates an IP allocation's address, MAC address, allocation type, status, linked Node, or notes.",
		Tags:        []string{"Networks & IPAM"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *updateIPAllocationRequest) (*ipAllocationOutput, error) {
		alloc, err := invSvc.UpdateIPAllocation(ctx, input.ID, inventory.UpdateIPAllocationInput{
			Address:        input.Body.Address,
			MACAddress:     input.Body.MACAddress,
			AllocationType: input.Body.AllocationType,
			Status:         input.Body.Status,
			NodeID:         input.Body.NodeID,
			Notes:          input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &ipAllocationOutput{Body: alloc}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-ip-allocation",
		Method:        http.MethodDelete,
		Path:          "/api/v1/ip-allocations/{id}",
		Summary:       "Delete IP allocation",
		Description:   "Deletes an IP allocation, freeing the IP address for reuse.",
		Tags:          []string{"Networks & IPAM"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *ipAllocationIDInput) (*struct{}, error) {
		if err := invSvc.DeleteIPAllocation(ctx, input.ID); err != nil {
			return nil, mapInventoryError(err)
		}
		return nil, nil
	})
}
