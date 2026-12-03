package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

type wikiEditorResponse struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
}

type wikiBreadcrumbResponse struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Slug  string `json:"slug"`
	Path  string `json:"path"`
}

type wikiPageResponse struct {
	ID           string                   `json:"id"`
	Title        string                   `json:"title"`
	Slug         string                   `json:"slug"`
	Path         string                   `json:"path"`
	Body         string                   `json:"body"`
	ParentPageID *string                  `json:"parent_page_id"`
	Breadcrumbs  []wikiBreadcrumbResponse `json:"breadcrumbs"`
	ChildCount   int                      `json:"child_count"`
	LastEditedBy *wikiEditorResponse      `json:"last_edited_by"`
	CreatedAt    string                   `json:"created_at"`
	UpdatedAt    string                   `json:"updated_at"`
}

func TestWikiPagesCRUDValidationAndLastEditedBy(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	// Unauthenticated request is rejected with 401.
	if rec := getRequest(t, handler, "/api/v1/wiki/pages/tree", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/wiki/pages/tree without auth: expected 401, got %d", rec.Code)
	}

	// Create root page with auto-generated slug from title.
	createRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title": "Network Architecture",
		"body":  "# Network\n\nOverview of VLANs.",
	}, cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/wiki/pages: expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}

	var netPage wikiPageResponse
	if err := json.Unmarshal(createRec.Body.Bytes(), &netPage); err != nil {
		t.Fatalf("decode created wiki page: %v", err)
	}
	if netPage.ID == "" || netPage.Title != "Network Architecture" || netPage.Slug != "network-architecture" || netPage.Path != "network-architecture" {
		t.Fatalf("unexpected created page: %+v", netPage)
	}
	if netPage.Body != "# Network\n\nOverview of VLANs." {
		t.Fatalf("unexpected body: %q", netPage.Body)
	}
	if netPage.LastEditedBy == nil || netPage.LastEditedBy.DisplayName != "Homelab Admin" || netPage.LastEditedBy.Email != "operator@homelab.local" {
		t.Fatalf("expected last_edited_by admin, got %+v", netPage.LastEditedBy)
	}
	if len(netPage.Breadcrumbs) != 1 || netPage.Breadcrumbs[0].Path != "network-architecture" {
		t.Fatalf("unexpected breadcrumbs: %+v", netPage.Breadcrumbs)
	}

	// Reserved slug "-" is rejected with 422.
	reservedRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title": "Reserved",
		"slug":  "-",
	}, cookie)
	if reservedRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("reserved slug '-': expected 422, got %d: %s", reservedRec.Code, reservedRec.Body.String())
	}

	// Duplicate root slug is rejected with 409 Conflict.
	dupRootRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title": "Another Network",
		"slug":  "network-architecture",
	}, cookie)
	if dupRootRec.Code != http.StatusConflict {
		t.Fatalf("duplicate root slug: expected 409, got %d: %s", dupRootRec.Code, dupRootRec.Body.String())
	}

	// Create two child pages under different parents with the SAME slug ("backups") -> allowed!
	proxmoxRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title": "Proxmox",
		"slug":  "proxmox",
	}, cookie)
	if proxmoxRec.Code != http.StatusCreated {
		t.Fatalf("create proxmox: expected 201, got %d: %s", proxmoxRec.Code, proxmoxRec.Body.String())
	}
	var proxmox wikiPageResponse
	_ = json.Unmarshal(proxmoxRec.Body.Bytes(), &proxmox)

	truenasRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title": "TrueNAS",
		"slug":  "truenas",
	}, cookie)
	if truenasRec.Code != http.StatusCreated {
		t.Fatalf("create truenas: expected 201, got %d: %s", truenasRec.Code, truenasRec.Body.String())
	}
	var truenas wikiPageResponse
	_ = json.Unmarshal(truenasRec.Body.Bytes(), &truenas)

	pveBackupsRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title":          "Backups",
		"parent_page_id": proxmox.ID,
	}, cookie)
	if pveBackupsRec.Code != http.StatusCreated {
		t.Fatalf("create proxmox/backups: expected 201, got %d: %s", pveBackupsRec.Code, pveBackupsRec.Body.String())
	}
	var pveBackups wikiPageResponse
	_ = json.Unmarshal(pveBackupsRec.Body.Bytes(), &pveBackups)
	if pveBackups.Path != "proxmox/backups" {
		t.Fatalf("expected path proxmox/backups, got %q", pveBackups.Path)
	}
	if len(pveBackups.Breadcrumbs) != 2 || pveBackups.Breadcrumbs[0].Path != "proxmox" || pveBackups.Breadcrumbs[1].Path != "proxmox/backups" {
		t.Fatalf("unexpected child breadcrumbs: %+v", pveBackups.Breadcrumbs)
	}

	tnBackupsRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title":          "Backups",
		"parent_page_id": truenas.ID,
	}, cookie)
	if tnBackupsRec.Code != http.StatusCreated {
		t.Fatalf("create truenas/backups: expected 201, got %d: %s", tnBackupsRec.Code, tnBackupsRec.Body.String())
	}

	// Duplicate sibling slug under the same parent is rejected with 409.
	dupChildRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title":          "Duplicate Backups",
		"slug":           "backups",
		"parent_page_id": proxmox.ID,
	}, cookie)
	if dupChildRec.Code != http.StatusConflict {
		t.Fatalf("duplicate sibling slug: expected 409, got %d: %s", dupChildRec.Code, dupChildRec.Body.String())
	}

	// Update title, slug, and body via PATCH.
	patchRec := patchJSON(t, handler, "/api/v1/wiki/pages/"+pveBackups.ID, map[string]any{
		"title": "PBS Backups",
		"slug":  "pbs-backups",
		"body":  "Updated body content.",
	}, cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/v1/wiki/pages/{id}: expected 200, got %d: %s", patchRec.Code, patchRec.Body.String())
	}
	var updated wikiPageResponse
	_ = json.Unmarshal(patchRec.Body.Bytes(), &updated)
	if updated.Title != "PBS Backups" || updated.Slug != "pbs-backups" || updated.Path != "proxmox/pbs-backups" || updated.Body != "Updated body content." {
		t.Fatalf("unexpected updated page: %+v", updated)
	}
	if updated.LastEditedBy == nil || updated.LastEditedBy.DisplayName != "Homelab Admin" {
		t.Fatalf("expected last_edited_by preserved on update, got %+v", updated.LastEditedBy)
	}

	// Updating slug to "-" is rejected with 422.
	badPatch := patchJSON(t, handler, "/api/v1/wiki/pages/"+pveBackups.ID, map[string]any{
		"slug": "-",
	}, cookie)
	if badPatch.Code != http.StatusUnprocessableEntity {
		t.Fatalf("PATCH slug '-': expected 422, got %d: %s", badPatch.Code, badPatch.Body.String())
	}

	// GET by ID returns the updated page.
	getRec := getRequest(t, handler, "/api/v1/wiki/pages/"+pveBackups.ID, "", cookie)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/wiki/pages/{id}: expected 200, got %d", getRec.Code)
	}

	// GET by Path resolves nested path.
	byPathRec := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path=proxmox/pbs-backups", "", cookie)
	if byPathRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/wiki/pages/by-path: expected 200, got %d: %s", byPathRec.Code, byPathRec.Body.String())
	}
	var foundByPath wikiPageResponse
	_ = json.Unmarshal(byPathRec.Body.Bytes(), &foundByPath)
	if foundByPath.ID != pveBackups.ID || foundByPath.Path != "proxmox/pbs-backups" {
		t.Fatalf("unexpected by-path result: %+v", foundByPath)
	}

	// Unknown Path returns 404.
	missingPathRec := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path=proxmox/does-not-exist", "", cookie)
	if missingPathRec.Code != http.StatusNotFound {
		t.Fatalf("unknown path: expected 404, got %d: %s", missingPathRec.Code, missingPathRec.Body.String())
	}

	// Usable with API token (read & write scopes).
	tokenRec := postJSON(t, handler, "/api/v1/auth/tokens", map[string]any{
		"name":   "wiki-bot",
		"scopes": []string{"read", "write"},
	}, cookie)
	if tokenRec.Code != http.StatusCreated {
		t.Fatalf("create api token: expected 201, got %d: %s", tokenRec.Code, tokenRec.Body.String())
	}
	var tokenResp struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(tokenRec.Body.Bytes(), &tokenResp)
	if !strings.HasPrefix(tokenResp.Secret, "homa_") {
		t.Fatalf("unexpected token secret: %q", tokenResp.Secret)
	}

	tokenGetRec := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path=proxmox/pbs-backups", tokenResp.Secret)
	if tokenGetRec.Code != http.StatusOK {
		t.Fatalf("GET by-path with API token: expected 200, got %d: %s", tokenGetRec.Code, tokenGetRec.Body.String())
	}
}

func TestWikiTreeSortingRecentAndMoves(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	createPage := func(title, slug string, parentID *string) wikiPageResponse {
		t.Helper()
		payload := map[string]any{"title": title}
		if slug != "" {
			payload["slug"] = slug
		}
		if parentID != nil {
			payload["parent_page_id"] = *parentID
		}
		rec := postJSON(t, handler, "/api/v1/wiki/pages", payload, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create page %q: expected 201, got %d: %s", title, rec.Code, rec.Body.String())
		}
		var out wikiPageResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode page %q: %v", title, err)
		}
		return out
	}

	// Create root pages out of alphabetical order.
	zeta := createPage("Zeta Storage", "zeta", nil)
	alpha := createPage("Alpha Network", "alpha", nil)
	vlans := createPage("VLANs", "vlans", &alpha.ID)
	iot := createPage("IoT", "iot", &vlans.ID)
	_ = createPage("DNS", "dns", &alpha.ID)

	// Tree siblings must be sorted alphabetically by title.
	treeRec := getRequest(t, handler, "/api/v1/wiki/pages/tree", "", cookie)
	if treeRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/wiki/pages/tree: expected 200, got %d: %s", treeRec.Code, treeRec.Body.String())
	}
	var treeResp struct {
		Roots []struct {
			ID       string `json:"id"`
			Title    string `json:"title"`
			Path     string `json:"path"`
			Children []struct {
				ID       string `json:"id"`
				Title    string `json:"title"`
				Path     string `json:"path"`
				Children []struct {
					ID   string `json:"id"`
					Path string `json:"path"`
				} `json:"children"`
			} `json:"children"`
		} `json:"roots"`
	}
	if err := json.Unmarshal(treeRec.Body.Bytes(), &treeResp); err != nil {
		t.Fatalf("decode tree: %v", err)
	}
	if len(treeResp.Roots) != 2 || treeResp.Roots[0].Title != "Alpha Network" || treeResp.Roots[1].Title != "Zeta Storage" {
		t.Fatalf("expected roots sorted alphabetically, got %+v", treeResp.Roots)
	}
	if len(treeResp.Roots[0].Children) != 2 || treeResp.Roots[0].Children[0].Title != "DNS" || treeResp.Roots[0].Children[1].Title != "VLANs" {
		t.Fatalf("expected Alpha children sorted alphabetically, got %+v", treeResp.Roots[0].Children)
	}
	if len(treeResp.Roots[0].Children[1].Children) != 1 || treeResp.Roots[0].Children[1].Children[0].Path != "alpha/vlans/iot" {
		t.Fatalf("expected nested iot path alpha/vlans/iot, got %+v", treeResp.Roots[0].Children[1].Children)
	}

	// Cyclic moves: moving Alpha under itself or under its descendant (IoT) must return 422.
	selfMoveRec := postJSON(t, handler, "/api/v1/wiki/pages/"+alpha.ID+"/move", map[string]any{
		"parent_page_id": alpha.ID,
	}, cookie)
	if selfMoveRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("move page under itself: expected 422, got %d: %s", selfMoveRec.Code, selfMoveRec.Body.String())
	}

	descMoveRec := postJSON(t, handler, "/api/v1/wiki/pages/"+alpha.ID+"/move", map[string]any{
		"parent_page_id": iot.ID,
	}, cookie)
	if descMoveRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("move page under descendant: expected 422, got %d: %s", descMoveRec.Code, descMoveRec.Body.String())
	}

	// Valid move: move VLANs under Zeta -> path becomes zeta/vlans, and IoT becomes zeta/vlans/iot.
	moveRec := postJSON(t, handler, "/api/v1/wiki/pages/"+vlans.ID+"/move", map[string]any{
		"parent_page_id": zeta.ID,
	}, cookie)
	if moveRec.Code != http.StatusOK {
		t.Fatalf("move vlans under zeta: expected 200, got %d: %s", moveRec.Code, moveRec.Body.String())
	}
	var movedVlans wikiPageResponse
	_ = json.Unmarshal(moveRec.Body.Bytes(), &movedVlans)
	if movedVlans.Path != "zeta/vlans" {
		t.Fatalf("expected moved path zeta/vlans, got %q", movedVlans.Path)
	}

	iotByPath := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path=zeta/vlans/iot", "", cookie)
	if iotByPath.Code != http.StatusOK {
		t.Fatalf("lookup moved descendant by path: expected 200, got %d: %s", iotByPath.Code, iotByPath.Body.String())
	}

	// Move VLANs to root (parent_page_id: "").
	toRootRec := postJSON(t, handler, "/api/v1/wiki/pages/"+vlans.ID+"/move", map[string]any{
		"parent_page_id": "",
	}, cookie)
	if toRootRec.Code != http.StatusOK {
		t.Fatalf("move vlans to root: expected 200, got %d: %s", toRootRec.Code, toRootRec.Body.String())
	}
	var rootVlans wikiPageResponse
	_ = json.Unmarshal(toRootRec.Body.Bytes(), &rootVlans)
	if rootVlans.ParentPageID != nil || rootVlans.Path != "vlans" {
		t.Fatalf("expected root vlans, got %+v", rootVlans)
	}

	// Recently updated list returns most recently updated first (VLANs was just moved).
	recentRec := getRequest(t, handler, "/api/v1/wiki/pages/recent?limit=3", "", cookie)
	if recentRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/wiki/pages/recent: expected 200, got %d: %s", recentRec.Code, recentRec.Body.String())
	}
	var recentResp struct {
		Pages []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Path  string `json:"path"`
		} `json:"pages"`
	}
	_ = json.Unmarshal(recentRec.Body.Bytes(), &recentResp)
	if len(recentResp.Pages) != 3 || recentResp.Pages[0].ID != vlans.ID || recentResp.Pages[0].Path != "vlans" {
		t.Fatalf("expected vlans first in recent list, got %+v", recentResp.Pages)
	}
}

func TestWikiDeleteReparentingAndCollisionRejection(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	createPage := func(title, slug string, parentID *string) wikiPageResponse {
		t.Helper()
		payload := map[string]any{"title": title, "slug": slug}
		if parentID != nil {
			payload["parent_page_id"] = *parentID
		}
		rec := postJSON(t, handler, "/api/v1/wiki/pages", payload, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create page %q: expected 201, got %d: %s", title, rec.Code, rec.Body.String())
		}
		var out wikiPageResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}

	// Structure:
	//   root-a (slug: "a")
	//     ├── mid (slug: "mid")
	//     │     ├── child-x (slug: "x")
	//     │     └── child-mid (slug: "mid")  <-- same slug as its parent!
	//     └── existing-x (slug: "x")         <-- collides with child-x if mid is deleted!
	rootA := createPage("Root A", "a", nil)
	mid := createPage("Mid", "mid", &rootA.ID)
	childX := createPage("Child X", "x", &mid.ID)
	childMid := createPage("Child Mid", "mid", &mid.ID)
	existingX := createPage("Existing X", "x", &rootA.ID)

	// Deleting mid must be rejected with 409 listing the collision on slug "x".
	failDelRec := deleteRequest(t, handler, "/api/v1/wiki/pages/"+mid.ID, "", cookie)
	if failDelRec.Code != http.StatusConflict {
		t.Fatalf("delete with slug collision: expected 409, got %d: %s", failDelRec.Code, failDelRec.Body.String())
	}
	var errBody struct {
		Detail string `json:"detail"`
	}
	_ = json.Unmarshal(failDelRec.Body.Bytes(), &errBody)
	if !strings.Contains(errBody.Detail, `"x"`) {
		t.Fatalf("expected collision error to mention slug \"x\", got: %s", errBody.Detail)
	}

	// Verify atomic rollback: mid and its children are untouched.
	stillThere := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path=a/mid/x", "", cookie)
	if stillThere.Code != http.StatusOK {
		t.Fatalf("expected a/mid/x to remain intact after rejected delete, got %d", stillThere.Code)
	}

	// Resolve collision by deleting existing-x.
	delExisting := deleteRequest(t, handler, "/api/v1/wiki/pages/"+existingX.ID, "", cookie)
	if delExisting.Code != http.StatusNoContent {
		t.Fatalf("delete leaf existing-x: expected 204, got %d: %s", delExisting.Code, delExisting.Body.String())
	}

	// Now deleting mid succeeds: child-x moves to a/x, and child-mid takes over a/mid!
	delMid := deleteRequest(t, handler, "/api/v1/wiki/pages/"+mid.ID, "", cookie)
	if delMid.Code != http.StatusNoContent {
		t.Fatalf("delete mid after resolving collision: expected 204, got %d: %s", delMid.Code, delMid.Body.String())
	}

	// Verify mid is gone (404 by ID).
	if gone := getRequest(t, handler, "/api/v1/wiki/pages/"+mid.ID, "", cookie); gone.Code != http.StatusNotFound {
		t.Fatalf("deleted mid should return 404, got %d", gone.Code)
	}

	// Verify both children were re-parented to rootA.
	gotChildX := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path=a/x", "", cookie)
	if gotChildX.Code != http.StatusOK {
		t.Fatalf("re-parented child-x at a/x: expected 200, got %d: %s", gotChildX.Code, gotChildX.Body.String())
	}
	var cx wikiPageResponse
	_ = json.Unmarshal(gotChildX.Body.Bytes(), &cx)
	if cx.ID != childX.ID || cx.ParentPageID == nil || *cx.ParentPageID != rootA.ID {
		t.Fatalf("unexpected re-parented child-x: %+v", cx)
	}

	gotChildMid := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path=a/mid", "", cookie)
	if gotChildMid.Code != http.StatusOK {
		t.Fatalf("re-parented child-mid at a/mid: expected 200, got %d: %s", gotChildMid.Code, gotChildMid.Body.String())
	}
	var cm wikiPageResponse
	_ = json.Unmarshal(gotChildMid.Body.Bytes(), &cm)
	if cm.ID != childMid.ID || cm.ParentPageID == nil || *cm.ParentPageID != rootA.ID {
		t.Fatalf("unexpected re-parented child-mid: %+v", cm)
	}

	// Deleting rootA moves child-x and child-mid up to root.
	delRootA := deleteRequest(t, handler, "/api/v1/wiki/pages/"+rootA.ID, "", cookie)
	if delRootA.Code != http.StatusNoContent {
		t.Fatalf("delete rootA: expected 204, got %d: %s", delRootA.Code, delRootA.Body.String())
	}

	gotRootX := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path=x", "", cookie)
	if gotRootX.Code != http.StatusOK {
		t.Fatalf("re-parented child-x at root x: expected 200, got %d: %s", gotRootX.Code, gotRootX.Body.String())
	}
}
