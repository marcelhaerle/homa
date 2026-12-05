package inventory

// EntityType identifies a first-class Entity tracked by Homa.
type EntityType string

const (
	EntityTypeNode             EntityType = "node"
	EntityTypeSubnet           EntityType = "subnet"
	EntityTypeIP               EntityType = "ip"
	EntityTypeService          EntityType = "service"
	EntityTypeDNSZone          EntityType = "dns_zone"
	EntityTypeDNSRecord        EntityType = "dns_record"
	EntityTypeProxyRoute       EntityType = "proxy_route"
	EntityTypeAutomationTarget EntityType = "automation_target"
)

// AllEntityTypes returns every Entity type known to the inventory.
// Any new Entity type added here must also be registered in the Wiki mentionable registry;
// enforced by the mentionable registry completeness test.
func AllEntityTypes() []EntityType {
	return []EntityType{
		EntityTypeNode,
		EntityTypeSubnet,
		EntityTypeIP,
		EntityTypeService,
		EntityTypeDNSZone,
		EntityTypeDNSRecord,
		EntityTypeProxyRoute,
		EntityTypeAutomationTarget,
	}
}
