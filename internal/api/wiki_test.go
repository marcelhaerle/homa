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

func createTestWikiPage(t *testing.T, handler http.Handler, cookie *http.Cookie, title, slug string, parentID *string) wikiPageResponse {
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
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode page %q: %v", title, err)
	}
	return out
}

func assertWikiPathResolves(t *testing.T, handler http.Handler, cookie *http.Cookie, lookupPath, expectedID, canonicalPath string) {
	t.Helper()
	rec := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path="+lookupPath, "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET by-path %q: expected 200, got %d: %s", lookupPath, rec.Code, rec.Body.String())
	}
	var got wikiPageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode by-path %q: %v", lookupPath, err)
	}
	if got.ID != expectedID || got.Path != canonicalPath {
		t.Fatalf("by-path %q: expected id=%s path=%q, got id=%s path=%q", lookupPath, expectedID, canonicalPath, got.ID, got.Path)
	}
}

func TestWikiPathRedirectsAfterRenameAndDescendants(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	net := createTestWikiPage(t, handler, cookie, "Network", "net", nil)
	vlans := createTestWikiPage(t, handler, cookie, "VLANs", "vlans", &net.ID)
	iot := createTestWikiPage(t, handler, cookie, "IoT", "iot", &vlans.ID)

	// Rename root slug from "net" -> "network".
	patchRec := patchJSON(t, handler, "/api/v1/wiki/pages/"+net.ID, map[string]any{
		"slug": "network",
	}, cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("rename net -> network: expected 200, got %d: %s", patchRec.Code, patchRec.Body.String())
	}

	// Old paths for the renamed page and all its descendants resolve to the canonical paths.
	assertWikiPathResolves(t, handler, cookie, "net", net.ID, "network")
	assertWikiPathResolves(t, handler, cookie, "net/vlans", vlans.ID, "network/vlans")
	assertWikiPathResolves(t, handler, cookie, "net/vlans/iot", iot.ID, "network/vlans/iot")
}

func TestWikiPathRedirectsAfterMoveAndAncestorMove(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	infra := createTestWikiPage(t, handler, cookie, "Infra", "infra", nil)
	net := createTestWikiPage(t, handler, cookie, "Network", "network", nil)
	vlans := createTestWikiPage(t, handler, cookie, "VLANs", "vlans", &net.ID)
	iot := createTestWikiPage(t, handler, cookie, "IoT", "iot", &vlans.ID)

	// Move "network" under "infra" -> network becomes infra/network, vlans becomes infra/network/vlans, iot becomes infra/network/vlans/iot.
	moveUnderInfra := postJSON(t, handler, "/api/v1/wiki/pages/"+net.ID+"/move", map[string]any{
		"parent_page_id": infra.ID,
	}, cookie)
	if moveUnderInfra.Code != http.StatusOK {
		t.Fatalf("move network under infra: expected 200, got %d: %s", moveUnderInfra.Code, moveUnderInfra.Body.String())
	}

	assertWikiPathResolves(t, handler, cookie, "network", net.ID, "infra/network")
	assertWikiPathResolves(t, handler, cookie, "network/vlans", vlans.ID, "infra/network/vlans")
	assertWikiPathResolves(t, handler, cookie, "network/vlans/iot", iot.ID, "infra/network/vlans/iot")

	// Now move "vlans" to the root -> vlans becomes "vlans", iot becomes "vlans/iot".
	moveToRoot := postJSON(t, handler, "/api/v1/wiki/pages/"+vlans.ID+"/move", map[string]any{
		"parent_page_id": "",
	}, cookie)
	if moveToRoot.Code != http.StatusOK {
		t.Fatalf("move vlans to root: expected 200, got %d: %s", moveToRoot.Code, moveToRoot.Body.String())
	}

	// Both historical paths (from before the first move AND before the root move) reach vlans and iot in one hop.
	assertWikiPathResolves(t, handler, cookie, "network/vlans", vlans.ID, "vlans")
	assertWikiPathResolves(t, handler, cookie, "infra/network/vlans", vlans.ID, "vlans")
	assertWikiPathResolves(t, handler, cookie, "network/vlans/iot", iot.ID, "vlans/iot")
	assertWikiPathResolves(t, handler, cookie, "infra/network/vlans/iot", iot.ID, "vlans/iot")
}

func TestWikiPathRedirectsChainsTakeoverAndDeleteCleanup(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	// 1. Repeated renames: v1 -> v2 -> v3 -> v4.
	page := createTestWikiPage(t, handler, cookie, "Runbook", "v1", nil)
	for _, nextSlug := range []string{"v2", "v3", "v4"} {
		rec := patchJSON(t, handler, "/api/v1/wiki/pages/"+page.ID, map[string]any{"slug": nextSlug}, cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("rename to %q: expected 200, got %d: %s", nextSlug, rec.Code, rec.Body.String())
		}
	}
	for _, oldPath := range []string{"v1", "v2", "v3"} {
		assertWikiPathResolves(t, handler, cookie, oldPath, page.ID, "v4")
	}

	// 2. Takeover by a newly created Page on "v1": live Page wins, redirect is removed.
	replacement := createTestWikiPage(t, handler, cookie, "New V1", "v1", nil)
	assertWikiPathResolves(t, handler, cookie, "v1", replacement.ID, "v1")
	assertWikiPathResolves(t, handler, cookie, "v2", page.ID, "v4")

	// Deleting the replacement leaves "v1" as 404 (the removed redirect does not resurrect).
	delRepl := deleteRequest(t, handler, "/api/v1/wiki/pages/"+replacement.ID, "", cookie)
	if delRepl.Code != http.StatusNoContent {
		t.Fatalf("delete replacement: expected 204, got %d: %s", delRepl.Code, delRepl.Body.String())
	}
	if rec := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path=v1", "", cookie); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted takeover path v1: expected 404, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Takeover by moving a child Page to root onto redirected Path "v2": moved Page wins, redirect removed.
	holder := createTestWikiPage(t, handler, cookie, "Holder", "holder", nil)
	mover := createTestWikiPage(t, handler, cookie, "Mover", "v2", &holder.ID)
	moveRec := postJSON(t, handler, "/api/v1/wiki/pages/"+mover.ID+"/move", map[string]any{
		"parent_page_id": "",
	}, cookie)
	if moveRec.Code != http.StatusOK {
		t.Fatalf("move mover to root v2: expected 200, got %d: %s", moveRec.Code, moveRec.Body.String())
	}
	assertWikiPathResolves(t, handler, cookie, "v2", mover.ID, "v2")
	assertWikiPathResolves(t, handler, cookie, "holder/v2", mover.ID, "v2")

	// Deleting mover proves the old redirect at "v2" was removed (does not fall back to "page").
	delMover := deleteRequest(t, handler, "/api/v1/wiki/pages/"+mover.ID, "", cookie)
	if delMover.Code != http.StatusNoContent {
		t.Fatalf("delete mover: expected 204, got %d: %s", delMover.Code, delMover.Body.String())
	}
	if rec := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path=v2", "", cookie); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted move-takeover path v2: expected 404, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Deleting "page" removes all redirects pointing at it ("v3" becomes 404).
	delPage := deleteRequest(t, handler, "/api/v1/wiki/pages/"+page.ID, "", cookie)
	if delPage.Code != http.StatusNoContent {
		t.Fatalf("delete page: expected 204, got %d: %s", delPage.Code, delPage.Body.String())
	}
	for _, gonePath := range []string{"v3", "v4"} {
		if rec := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path="+gonePath, "", cookie); rec.Code != http.StatusNotFound {
			t.Fatalf("deleted page path %q: expected 404, got %d: %s", gonePath, rec.Code, rec.Body.String())
		}
	}

	// 5. Deleting a parent with children removes the parent's redirects and keeps re-parented children reachable via their old Paths.
	section := createTestWikiPage(t, handler, cookie, "Section", "section", nil)
	leaf := createTestWikiPage(t, handler, cookie, "Leaf", "leaf", &section.ID)
	delSection := deleteRequest(t, handler, "/api/v1/wiki/pages/"+section.ID, "", cookie)
	if delSection.Code != http.StatusNoContent {
		t.Fatalf("delete section: expected 204, got %d: %s", delSection.Code, delSection.Body.String())
	}
	if rec := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path=section", "", cookie); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted parent path section: expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
	assertWikiPathResolves(t, handler, cookie, "section/leaf", leaf.ID, "leaf")
}

type wikiEditConflictResponse struct {
	Title       string           `json:"title"`
	Status      int              `json:"status"`
	Detail      string           `json:"detail"`
	Code        string           `json:"code"`
	CurrentPage wikiPageResponse `json:"current_page"`
}

func TestWikiEditConflictDetection(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	parent := createTestWikiPage(t, handler, cookie, "Runbooks", "runbooks", nil)
	page := createTestWikiPage(t, handler, cookie, "Backup Strategy", "backup-strategy", nil)
	initialUpdatedAt := page.UpdatedAt

	// 1. Fresh update with matching expected_updated_at succeeds.
	freshPatch := patchJSON(t, handler, "/api/v1/wiki/pages/"+page.ID, map[string]any{
		"body":                "Updated from tab A",
		"expected_updated_at": initialUpdatedAt,
	}, cookie)
	if freshPatch.Code != http.StatusOK {
		t.Fatalf("fresh PATCH: expected 200, got %d: %s", freshPatch.Code, freshPatch.Body.String())
	}
	var v2 wikiPageResponse
	if err := json.Unmarshal(freshPatch.Body.Bytes(), &v2); err != nil {
		t.Fatalf("decode v2 page: %v", err)
	}
	if v2.Body != "Updated from tab A" {
		t.Fatalf("expected updated body, got %q", v2.Body)
	}
	if v2.UpdatedAt == initialUpdatedAt {
		t.Fatalf("expected updated_at to advance on update, stayed %q", v2.UpdatedAt)
	}

	// 2. Stale update with old expected_updated_at returns 409 Conflict with current_page.
	stalePatch := patchJSON(t, handler, "/api/v1/wiki/pages/"+page.ID, map[string]any{
		"body":                "Stale edit from tab B",
		"expected_updated_at": initialUpdatedAt,
	}, cookie)
	if stalePatch.Code != http.StatusConflict {
		t.Fatalf("stale PATCH: expected 409, got %d: %s", stalePatch.Code, stalePatch.Body.String())
	}
	var conflict wikiEditConflictResponse
	if err := json.Unmarshal(stalePatch.Body.Bytes(), &conflict); err != nil {
		t.Fatalf("decode 409 conflict body: %v", err)
	}
	if conflict.Code != "edit_conflict" {
		t.Fatalf("expected conflict code 'edit_conflict', got %q", conflict.Code)
	}
	if conflict.CurrentPage.ID != page.ID || conflict.CurrentPage.Body != "Updated from tab A" || conflict.CurrentPage.UpdatedAt != v2.UpdatedAt {
		t.Fatalf("expected current_page to match v2, got %+v", conflict.CurrentPage)
	}
	if conflict.CurrentPage.LastEditedBy == nil || conflict.CurrentPage.LastEditedBy.DisplayName != "Homelab Admin" {
		t.Fatalf("expected current_page.last_edited_by to be populated, got %+v", conflict.CurrentPage.LastEditedBy)
	}

	// Verify the stale edit was NOT persisted.
	getRec := getRequest(t, handler, "/api/v1/wiki/pages/"+page.ID, "", cookie)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET after stale PATCH: expected 200, got %d", getRec.Code)
	}
	var afterStale wikiPageResponse
	_ = json.Unmarshal(getRec.Body.Bytes(), &afterStale)
	if afterStale.Body != "Updated from tab A" {
		t.Fatalf("stale PATCH overwrote body: got %q", afterStale.Body)
	}

	// 3. Stale move with old expected_updated_at returns 409 Conflict with current_page.
	staleMove := postJSON(t, handler, "/api/v1/wiki/pages/"+page.ID+"/move", map[string]any{
		"parent_page_id":      parent.ID,
		"expected_updated_at": initialUpdatedAt,
	}, cookie)
	if staleMove.Code != http.StatusConflict {
		t.Fatalf("stale move: expected 409, got %d: %s", staleMove.Code, staleMove.Body.String())
	}
	var moveConflict wikiEditConflictResponse
	if err := json.Unmarshal(staleMove.Body.Bytes(), &moveConflict); err != nil {
		t.Fatalf("decode stale move conflict: %v", err)
	}
	if moveConflict.Code != "edit_conflict" || moveConflict.CurrentPage.UpdatedAt != v2.UpdatedAt {
		t.Fatalf("unexpected stale move conflict payload: %+v", moveConflict)
	}

	// 4. Fresh move with v2's updated_at succeeds.
	freshMove := postJSON(t, handler, "/api/v1/wiki/pages/"+page.ID+"/move", map[string]any{
		"parent_page_id":      parent.ID,
		"expected_updated_at": v2.UpdatedAt,
	}, cookie)
	if freshMove.Code != http.StatusOK {
		t.Fatalf("fresh move: expected 200, got %d: %s", freshMove.Code, freshMove.Body.String())
	}
	var v3 wikiPageResponse
	_ = json.Unmarshal(freshMove.Body.Bytes(), &v3)
	if v3.Path != "runbooks/backup-strategy" {
		t.Fatalf("expected moved path runbooks/backup-strategy, got %q", v3.Path)
	}

	// 5. Update without expected_updated_at succeeds (explicit overwrite / simple API script path).
	overwritePatch := patchJSON(t, handler, "/api/v1/wiki/pages/"+page.ID, map[string]any{
		"body": "Overwritten without precondition",
	}, cookie)
	if overwritePatch.Code != http.StatusOK {
		t.Fatalf("overwrite PATCH without precondition: expected 200, got %d: %s", overwritePatch.Code, overwritePatch.Body.String())
	}
	var v4 wikiPageResponse
	_ = json.Unmarshal(overwritePatch.Body.Bytes(), &v4)
	if v4.Body != "Overwritten without precondition" {
		t.Fatalf("expected overwritten body, got %q", v4.Body)
	}

	// 6. Move without expected_updated_at succeeds.
	overwriteMove := postJSON(t, handler, "/api/v1/wiki/pages/"+page.ID+"/move", map[string]any{
		"parent_page_id": "",
	}, cookie)
	if overwriteMove.Code != http.StatusOK {
		t.Fatalf("move without precondition: expected 200, got %d: %s", overwriteMove.Code, overwriteMove.Body.String())
	}
	var v5 wikiPageResponse
	_ = json.Unmarshal(overwriteMove.Body.Bytes(), &v5)
	if v5.Path != "backup-strategy" {
		t.Fatalf("expected root path backup-strategy, got %q", v5.Path)
	}
}
