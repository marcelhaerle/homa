package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func patchJSON(t *testing.T, handler http.Handler, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return doRequest(t, handler, http.MethodPatch, path, body, "", cookies...)
}

func TestSharedTagsCRUDAndValidation(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	// Unauthenticated request is rejected with 401.
	if rec := getRequest(t, handler, "/api/v1/tags", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/tags without auth: expected 401, got %d", rec.Code)
	}

	// Create tag with valid hex color.
	createRec := postJSON(t, handler, "/api/v1/tags", map[string]string{
		"name":  "Production",
		"color": "#3ea875",
	}, cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/tags: expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}

	var created struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Slug  string `json:"slug"`
		Color string `json:"color"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created tag: %v", err)
	}
	if created.ID == "" || created.Name != "Production" || created.Slug != "production" || created.Color != "#3ea875" {
		t.Fatalf("unexpected created tag: %+v", created)
	}

	// Duplicate slug (case-insensitive) returns 409 Conflict.
	dupRec := postJSON(t, handler, "/api/v1/tags", map[string]string{
		"name":  "production",
		"color": "#4c8fd6",
	}, cookie)
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("duplicate tag: expected 409, got %d: %s", dupRec.Code, dupRec.Body.String())
	}

	// Invalid hex color returns 422.
	badColorRec := postJSON(t, handler, "/api/v1/tags", map[string]string{
		"name":  "Invalid Color",
		"color": "not-a-hex",
	}, cookie)
	if badColorRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid tag color: expected 422, got %d: %s", badColorRec.Code, badColorRec.Body.String())
	}

	// Update tag name and color.
	patchRec := patchJSON(t, handler, "/api/v1/tags/"+created.ID, map[string]string{
		"name":  "Prod Core",
		"color": "#d49a3a",
	}, cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/v1/tags/{id}: expected 200, got %d: %s", patchRec.Code, patchRec.Body.String())
	}
	var updated struct {
		Name  string `json:"name"`
		Slug  string `json:"slug"`
		Color string `json:"color"`
	}
	if err := json.Unmarshal(patchRec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated tag: %v", err)
	}
	if updated.Name != "Prod Core" || updated.Slug != "prod-core" || updated.Color != "#d49a3a" {
		t.Fatalf("unexpected updated tag: %+v", updated)
	}

	// List tags returns the updated tag.
	listRec := getRequest(t, handler, "/api/v1/tags", "", cookie)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/tags: expected 200, got %d", listRec.Code)
	}
	var listed struct {
		Tags []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"tags"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode tags list: %v", err)
	}
	if len(listed.Tags) != 1 || listed.Tags[0].ID != created.ID || listed.Tags[0].Name != "Prod Core" {
		t.Fatalf("unexpected listed tags: %+v", listed.Tags)
	}

	// Delete tag succeeds with 204 and removes it from list.
	delRec := deleteRequest(t, handler, "/api/v1/tags/"+created.ID, "", cookie)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/v1/tags/{id}: expected 204, got %d: %s", delRec.Code, delRec.Body.String())
	}

	afterDel := getRequest(t, handler, "/api/v1/tags", "", cookie)
	if err := json.Unmarshal(afterDel.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode tags after delete: %v", err)
	}
	if len(listed.Tags) != 0 {
		t.Fatalf("expected 0 tags after delete, got %d", len(listed.Tags))
	}
}

func TestHierarchicalNodesCRUDCycleRejectionTagsAndMarkdownNotes(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	// Create two shared tags.
	tagProdRec := postJSON(t, handler, "/api/v1/tags", map[string]string{"name": "prod", "color": "#3ea875"}, cookie)
	tagEdgeRec := postJSON(t, handler, "/api/v1/tags", map[string]string{"name": "edge", "color": "#4c8fd6"}, cookie)
	if tagProdRec.Code != http.StatusCreated || tagEdgeRec.Code != http.StatusCreated {
		t.Fatalf("create tags failed: %d / %d", tagProdRec.Code, tagEdgeRec.Code)
	}
	var tagProd, tagEdge struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(tagProdRec.Body.Bytes(), &tagProd)
	_ = json.Unmarshal(tagEdgeRec.Body.Bytes(), &tagEdge)

	// Create root bare-metal hypervisor.
	rootRec := postJSON(t, handler, "/api/v1/nodes", map[string]any{
		"name":      "pve-01",
		"node_type": "bare_metal",
		"status":    "active",
		"tag_ids":   []string{tagProd.ID},
		"notes":     "# pve-01\n\nPrimary **Proxmox** host.",
	}, cookie)
	if rootRec.Code != http.StatusCreated {
		t.Fatalf("create root node: expected 201, got %d: %s", rootRec.Code, rootRec.Body.String())
	}
	var rootNode struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rootRec.Body.Bytes(), &rootNode)

	// Create child VM under pve-01.
	childRec := postJSON(t, handler, "/api/v1/nodes", map[string]any{
		"name":           "k3s-worker-1",
		"node_type":      "vm",
		"status":         "active",
		"parent_node_id": rootNode.ID,
		"tag_ids":        []string{tagProd.ID, tagEdge.ID},
		"notes":          "Runs workloads.",
	}, cookie)
	if childRec.Code != http.StatusCreated {
		t.Fatalf("create child node: expected 201, got %d: %s", childRec.Code, childRec.Body.String())
	}
	var childNode struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(childRec.Body.Bytes(), &childNode)

	// Create grandchild LXC under k3s-worker-1.
	grandRec := postJSON(t, handler, "/api/v1/nodes", map[string]any{
		"name":           "caddy-lxc",
		"node_type":      "lxc",
		"status":         "maintenance",
		"parent_node_id": childNode.ID,
		"notes":          "Reverse proxy container.",
	}, cookie)
	if grandRec.Code != http.StatusCreated {
		t.Fatalf("create grandchild node: expected 201, got %d: %s", grandRec.Code, grandRec.Body.String())
	}
	var grandNode struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(grandRec.Body.Bytes(), &grandNode)

	// Detail endpoint returns full ancestor lineage, children, tags, and Markdown notes.
	grandDetailRec := getRequest(t, handler, "/api/v1/nodes/"+grandNode.ID, "", cookie)
	if grandDetailRec.Code != http.StatusOK {
		t.Fatalf("GET grandchild detail: expected 200, got %d: %s", grandDetailRec.Code, grandDetailRec.Body.String())
	}
	var grandDetail struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Notes     string `json:"notes"`
		Ancestors []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"ancestors"`
		Children []struct {
			ID string `json:"id"`
		} `json:"children"`
	}
	if err := json.Unmarshal(grandDetailRec.Body.Bytes(), &grandDetail); err != nil {
		t.Fatalf("decode grandchild detail: %v", err)
	}
	if len(grandDetail.Ancestors) != 2 || grandDetail.Ancestors[0].ID != rootNode.ID || grandDetail.Ancestors[1].ID != childNode.ID {
		t.Fatalf("expected ancestors [pve-01, k3s-worker-1], got %+v", grandDetail.Ancestors)
	}

	rootDetailRec := getRequest(t, handler, "/api/v1/nodes/"+rootNode.ID, "", cookie)
	var rootDetail struct {
		Notes string `json:"notes"`
		Tags  []struct {
			ID string `json:"id"`
		} `json:"tags"`
		Children []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"children"`
	}
	_ = json.Unmarshal(rootDetailRec.Body.Bytes(), &rootDetail)
	if len(rootDetail.Children) != 1 || rootDetail.Children[0].ID != childNode.ID {
		t.Fatalf("expected root children [k3s-worker-1], got %+v", rootDetail.Children)
	}
	if len(rootDetail.Tags) != 1 || rootDetail.Tags[0].ID != tagProd.ID {
		t.Fatalf("expected root tag [prod], got %+v", rootDetail.Tags)
	}
	if rootDetail.Notes != "# pve-01\n\nPrimary **Proxmox** host." {
		t.Fatalf("unexpected root notes: %q", rootDetail.Notes)
	}

	// Hierarchy tree endpoint returns nested structure.
	treeRec := getRequest(t, handler, "/api/v1/nodes/tree", "", cookie)
	if treeRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/nodes/tree: expected 200, got %d: %s", treeRec.Code, treeRec.Body.String())
	}
	var treeBody struct {
		Roots []struct {
			ID       string `json:"id"`
			Children []struct {
				ID       string `json:"id"`
				Children []struct {
					ID string `json:"id"`
				} `json:"children"`
			} `json:"children"`
		} `json:"roots"`
	}
	if err := json.Unmarshal(treeRec.Body.Bytes(), &treeBody); err != nil {
		t.Fatalf("decode node tree: %v", err)
	}
	if len(treeBody.Roots) != 1 || treeBody.Roots[0].ID != rootNode.ID ||
		len(treeBody.Roots[0].Children) != 1 || treeBody.Roots[0].Children[0].ID != childNode.ID ||
		len(treeBody.Roots[0].Children[0].Children) != 1 || treeBody.Roots[0].Children[0].Children[0].ID != grandNode.ID {
		t.Fatalf("unexpected tree hierarchy: %+v", treeBody.Roots)
	}

	// Self-parenting is rejected with 422.
	selfParentRec := patchJSON(t, handler, "/api/v1/nodes/"+rootNode.ID, map[string]any{
		"parent_node_id": rootNode.ID,
	}, cookie)
	if selfParentRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("self-parenting: expected 422, got %d: %s", selfParentRec.Code, selfParentRec.Body.String())
	}

	// Cyclic hierarchy (pve-01 -> caddy-lxc) is rejected with 422.
	cycleRec := patchJSON(t, handler, "/api/v1/nodes/"+rootNode.ID, map[string]any{
		"parent_node_id": grandNode.ID,
	}, cookie)
	if cycleRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("cyclic hierarchy: expected 422, got %d: %s", cycleRec.Code, cycleRec.Body.String())
	}

	// Update Markdown notes and replace tags cleanly.
	updateNotesRec := patchJSON(t, handler, "/api/v1/nodes/"+childNode.ID, map[string]any{
		"notes":   "## Updated Runbook\n\n- Reboot window: Sunday 03:00 UTC",
		"tag_ids": []string{tagEdge.ID},
	}, cookie)
	if updateNotesRec.Code != http.StatusOK {
		t.Fatalf("PATCH node notes/tags: expected 200, got %d: %s", updateNotesRec.Code, updateNotesRec.Body.String())
	}
	var updatedChild struct {
		Notes string `json:"notes"`
		Tags  []struct {
			ID string `json:"id"`
		} `json:"tags"`
	}
	_ = json.Unmarshal(updateNotesRec.Body.Bytes(), &updatedChild)
	if updatedChild.Notes != "## Updated Runbook\n\n- Reboot window: Sunday 03:00 UTC" {
		t.Fatalf("notes did not persist: %q", updatedChild.Notes)
	}
	if len(updatedChild.Tags) != 1 || updatedChild.Tags[0].ID != tagEdge.ID {
		t.Fatalf("expected replaced tag [edge], got %+v", updatedChild.Tags)
	}

	// Deleting root node detaches child cleanly instead of failing.
	delRootRec := deleteRequest(t, handler, "/api/v1/nodes/"+rootNode.ID, "", cookie)
	if delRootRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE root node: expected 204, got %d: %s", delRootRec.Code, delRootRec.Body.String())
	}
	childAfterDelRec := getRequest(t, handler, "/api/v1/nodes/"+childNode.ID, "", cookie)
	var childAfterDel struct {
		ParentNodeID *string `json:"parent_node_id"`
		Ancestors    []any   `json:"ancestors"`
	}
	_ = json.Unmarshal(childAfterDelRec.Body.Bytes(), &childAfterDel)
	if childAfterDel.ParentNodeID != nil || len(childAfterDel.Ancestors) != 0 {
		t.Fatalf("expected detached child with no parent/ancestors, got %+v", childAfterDel)
	}
}

func TestNodesFilteringSortingPaginationAndTokenScopes(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	mustCreateTag := func(name, color string) string {
		rec := postJSON(t, handler, "/api/v1/tags", map[string]string{"name": name, "color": color}, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create tag %s: %d %s", name, rec.Code, rec.Body.String())
		}
		var out struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.ID
	}

	mustCreateNode := func(body map[string]any) string {
		rec := postJSON(t, handler, "/api/v1/nodes", body, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create node %v: %d %s", body["name"], rec.Code, rec.Body.String())
		}
		var out struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.ID
	}

	tagProd := mustCreateTag("prod", "#3ea875")
	tagNet := mustCreateTag("network", "#4c8fd6")

	alphaID := mustCreateNode(map[string]any{
		"name":      "alpha-host",
		"node_type": "bare_metal",
		"status":    "active",
		"tag_ids":   []string{tagProd},
	})
	_ = mustCreateNode(map[string]any{
		"name":           "bravo-vm",
		"node_type":      "vm",
		"status":         "active",
		"parent_node_id": alphaID,
		"tag_ids":        []string{tagProd},
	})
	_ = mustCreateNode(map[string]any{
		"name":           "charlie-lxc",
		"node_type":      "lxc",
		"status":         "maintenance",
		"parent_node_id": alphaID,
		"notes":          "Hosts internal postgres database.",
	})
	_ = mustCreateNode(map[string]any{
		"name":      "delta-switch",
		"node_type": "network_device",
		"status":    "offline",
		"tag_ids":   []string{tagNet},
	})
	_ = mustCreateNode(map[string]any{
		"name":      "echo-nas",
		"node_type": "appliance",
		"status":    "active",
	})

	type listPayload struct {
		Items []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			ParentName string `json:"parent_name"`
			ChildCount int    `json:"child_count"`
		} `json:"items"`
		Total      int `json:"total"`
		Page       int `json:"page"`
		PageSize   int `json:"page_size"`
		TotalPages int `json:"total_pages"`
	}

	queryNodes := func(query string) listPayload {
		rec := getRequest(t, handler, "/api/v1/nodes"+query, "", cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/nodes%s: expected 200, got %d: %s", query, rec.Code, rec.Body.String())
		}
		var out listPayload
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode nodes list: %v", err)
		}
		return out
	}

	// Filter by type, status, tag, parent UUID, root parent, and search text.
	byType := queryNodes("?node_type=vm")
	if byType.Total != 1 || byType.Items[0].Name != "bravo-vm" || byType.Items[0].ParentName != "alpha-host" {
		t.Fatalf("filter by node_type=vm: got %+v", byType)
	}

	byStatus := queryNodes("?status=maintenance")
	if byStatus.Total != 1 || byStatus.Items[0].Name != "charlie-lxc" {
		t.Fatalf("filter by status=maintenance: got %+v", byStatus)
	}

	byTag := queryNodes("?tag_id=" + tagProd)
	if byTag.Total != 2 || byTag.Items[0].Name != "alpha-host" || byTag.Items[1].Name != "bravo-vm" {
		t.Fatalf("filter by tag_id=prod: got %+v", byTag)
	}
	if byTag.Items[0].ChildCount != 2 {
		t.Errorf("expected alpha-host child_count=2, got %d", byTag.Items[0].ChildCount)
	}

	byParent := queryNodes("?parent_id=" + alphaID)
	if byParent.Total != 2 || byParent.Items[0].Name != "bravo-vm" || byParent.Items[1].Name != "charlie-lxc" {
		t.Fatalf("filter by parent_id: got %+v", byParent)
	}

	rootsOnly := queryNodes("?parent_id=root")
	if rootsOnly.Total != 3 {
		t.Fatalf("filter by parent_id=root: expected 3, got %+v", rootsOnly)
	}

	bySearch := queryNodes("?search=postgres")
	if bySearch.Total != 1 || bySearch.Items[0].Name != "charlie-lxc" {
		t.Fatalf("filter by search=postgres: got %+v", bySearch)
	}

	// Sorting descending + pagination.
	page1 := queryNodes("?sort_by=name&sort_dir=desc&page=1&page_size=2")
	if page1.Total != 5 || page1.TotalPages != 3 || len(page1.Items) != 2 ||
		page1.Items[0].Name != "echo-nas" || page1.Items[1].Name != "delta-switch" {
		t.Fatalf("page 1 desc: got %+v", page1)
	}

	page2 := queryNodes("?sort_by=name&sort_dir=desc&page=2&page_size=2")
	if len(page2.Items) != 2 || page2.Items[0].Name != "charlie-lxc" || page2.Items[1].Name != "bravo-vm" {
		t.Fatalf("page 2 desc: got %+v", page2)
	}

	// Read-only API token can read nodes/tags but receives 403 on writes.
	tokRec := postJSON(t, handler, "/api/v1/auth/tokens", map[string]any{
		"name":   "Read-Only Script",
		"scopes": []string{"read"},
	}, cookie)
	var tokOut struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tokOut)

	if rec := getRequest(t, handler, "/api/v1/nodes", tokOut.Secret); rec.Code != http.StatusOK {
		t.Fatalf("read token GET /api/v1/nodes: expected 200, got %d", rec.Code)
	}
	if rec := postJSONWithBearer(t, handler, "/api/v1/nodes", map[string]any{
		"name":      "blocked-node",
		"node_type": "vm",
	}, tokOut.Secret); rec.Code != http.StatusForbidden {
		t.Fatalf("read token POST /api/v1/nodes: expected 403, got %d", rec.Code)
	}
}
