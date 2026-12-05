package api_test

import (
	"encoding/json"
	"net/http"
	"net/url"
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

type wikiResolvedMentionResponse struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Label     string `json:"label"`
	DetailURL string `json:"detail_url"`
	Deleted   bool   `json:"deleted"`
}

type wikiPageResponse struct {
	ID           string                        `json:"id"`
	Title        string                        `json:"title"`
	Slug         string                        `json:"slug"`
	Path         string                        `json:"path"`
	Body         string                        `json:"body"`
	ParentPageID *string                       `json:"parent_page_id"`
	Breadcrumbs  []wikiBreadcrumbResponse      `json:"breadcrumbs"`
	ChildCount   int                           `json:"child_count"`
	Mentions     []wikiResolvedMentionResponse `json:"mentions"`
	LastEditedBy *wikiEditorResponse           `json:"last_edited_by"`
	CreatedAt    string                        `json:"created_at"`
	UpdatedAt    string                        `json:"updated_at"`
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

func TestWikiMentionsResolutionLabelRefreshDeletedTargetsAndPageBacklinks(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	// Create a Node and a target Wiki Page.
	nodeRec := postJSON(t, handler, "/api/v1/nodes", map[string]any{
		"name":      "pve01",
		"node_type": "bare_metal",
		"status":    "active",
	}, cookie)
	if nodeRec.Code != http.StatusCreated {
		t.Fatalf("create node: expected 201, got %d: %s", nodeRec.Code, nodeRec.Body.String())
	}
	var node struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(nodeRec.Body.Bytes(), &node); err != nil {
		t.Fatalf("decode node: %v", err)
	}

	targetPageRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title": "Storage Guide",
		"slug":  "storage-guide",
		"body":  "ZFS pools and datasets.",
	}, cookie)
	if targetPageRec.Code != http.StatusCreated {
		t.Fatalf("create target page: expected 201, got %d: %s", targetPageRec.Code, targetPageRec.Body.String())
	}
	var targetPage wikiPageResponse
	_ = json.Unmarshal(targetPageRec.Body.Bytes(), &targetPage)

	// Create a Page mentioning both with stale labels -> server refreshes live labels on save.
	sourceRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title": "Backup Runbook",
		"slug":  "backup-runbook",
		"body":  "Runs on [[node:" + node.ID + "|old-node-label]] following [[page:" + targetPage.ID + "|old-page-label]].",
	}, cookie)
	if sourceRec.Code != http.StatusCreated {
		t.Fatalf("create source page: expected 201, got %d: %s", sourceRec.Code, sourceRec.Body.String())
	}
	var sourcePage wikiPageResponse
	_ = json.Unmarshal(sourceRec.Body.Bytes(), &sourcePage)

	wantRefreshed := "Runs on [[node:" + node.ID + "|pve01]] following [[page:" + targetPage.ID + "|Storage Guide]]."
	if sourcePage.Body != wantRefreshed {
		t.Fatalf("expected live mention labels refreshed on save:\n got: %q\nwant: %q", sourcePage.Body, wantRefreshed)
	}
	if len(sourcePage.Mentions) != 2 {
		t.Fatalf("expected 2 resolved mentions, got %+v", sourcePage.Mentions)
	}
	if sourcePage.Mentions[0].Type != "node" || sourcePage.Mentions[0].ID != node.ID ||
		sourcePage.Mentions[0].Label != "pve01" || sourcePage.Mentions[0].DetailURL != "/nodes/"+node.ID ||
		sourcePage.Mentions[0].Deleted {
		t.Fatalf("unexpected resolved node mention: %+v", sourcePage.Mentions[0])
	}
	if sourcePage.Mentions[1].Type != "page" || sourcePage.Mentions[1].ID != targetPage.ID ||
		sourcePage.Mentions[1].Label != "Storage Guide" || sourcePage.Mentions[1].DetailURL != "/wiki/storage-guide" ||
		sourcePage.Mentions[1].Deleted {
		t.Fatalf("unexpected resolved page mention: %+v", sourcePage.Mentions[1])
	}

	// Page Backlinks lists Backup Runbook for Storage Guide.
	blRec := getRequest(t, handler, "/api/v1/wiki/pages/"+targetPage.ID+"/backlinks", "", cookie)
	if blRec.Code != http.StatusOK {
		t.Fatalf("GET backlinks: expected 200, got %d: %s", blRec.Code, blRec.Body.String())
	}
	var blPayload struct {
		Pages []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Path  string `json:"path"`
		} `json:"pages"`
	}
	if err := json.Unmarshal(blRec.Body.Bytes(), &blPayload); err != nil {
		t.Fatalf("decode backlinks: %v", err)
	}
	if len(blPayload.Pages) != 1 || blPayload.Pages[0].ID != sourcePage.ID || blPayload.Pages[0].Path != "backup-runbook" {
		t.Fatalf("expected backlink from Backup Runbook, got %+v", blPayload.Pages)
	}

	// Renaming the Node must NOT rewrite the Page body, but fetching the Page resolves the new current name.
	renameRec := patchJSON(t, handler, "/api/v1/nodes/"+node.ID, map[string]any{
		"name": "pve-primary",
	}, cookie)
	if renameRec.Code != http.StatusOK {
		t.Fatalf("rename node: expected 200, got %d: %s", renameRec.Code, renameRec.Body.String())
	}

	afterRenameRec := getRequest(t, handler, "/api/v1/wiki/pages/by-path?path=backup-runbook", "", cookie)
	if afterRenameRec.Code != http.StatusOK {
		t.Fatalf("get page after rename: expected 200, got %d: %s", afterRenameRec.Code, afterRenameRec.Body.String())
	}
	var afterRename wikiPageResponse
	_ = json.Unmarshal(afterRenameRec.Body.Bytes(), &afterRename)
	if !strings.Contains(afterRename.Body, "[[node:"+node.ID+"|pve01]]") {
		t.Fatalf("renaming a node must not rewrite page body, got %q", afterRename.Body)
	}
	if len(afterRename.Mentions) != 2 || afterRename.Mentions[0].Label != "pve-primary" || afterRename.Mentions[0].Deleted {
		t.Fatalf("expected resolved mention to show renamed node 'pve-primary', got %+v", afterRename.Mentions)
	}

	// Re-saving the Page refreshes the stored label to the renamed node's current name.
	resaveRec := patchJSON(t, handler, "/api/v1/wiki/pages/"+sourcePage.ID, map[string]any{
		"body": afterRename.Body + "\n\nVerified.",
	}, cookie)
	if resaveRec.Code != http.StatusOK {
		t.Fatalf("resave page: expected 200, got %d: %s", resaveRec.Code, resaveRec.Body.String())
	}
	var resaved wikiPageResponse
	_ = json.Unmarshal(resaveRec.Body.Bytes(), &resaved)
	if !strings.Contains(resaved.Body, "[[node:"+node.ID+"|pve-primary]]") {
		t.Fatalf("expected resave to refresh stored node label to pve-primary, got %q", resaved.Body)
	}

	// Deleting the Node and target Page must NOT rewrite the Page body; both report deleted=true with last-known labels.
	if delNode := deleteRequest(t, handler, "/api/v1/nodes/"+node.ID, "", cookie); delNode.Code != http.StatusNoContent {
		t.Fatalf("delete node: expected 204, got %d: %s", delNode.Code, delNode.Body.String())
	}
	if delPage := deleteRequest(t, handler, "/api/v1/wiki/pages/"+targetPage.ID, "", cookie); delPage.Code != http.StatusNoContent {
		t.Fatalf("delete target page: expected 204, got %d: %s", delPage.Code, delPage.Body.String())
	}

	afterDeleteRec := getRequest(t, handler, "/api/v1/wiki/pages/"+sourcePage.ID, "", cookie)
	if afterDeleteRec.Code != http.StatusOK {
		t.Fatalf("get page after target deletes: expected 200, got %d: %s", afterDeleteRec.Code, afterDeleteRec.Body.String())
	}
	var afterDelete wikiPageResponse
	_ = json.Unmarshal(afterDeleteRec.Body.Bytes(), &afterDelete)
	if !strings.Contains(afterDelete.Body, "[[node:"+node.ID+"|pve-primary]]") ||
		!strings.Contains(afterDelete.Body, "[[page:"+targetPage.ID+"|Storage Guide]]") {
		t.Fatalf("deleting targets must not remove mentions from body, got %q", afterDelete.Body)
	}
	if len(afterDelete.Mentions) != 2 {
		t.Fatalf("expected 2 mentions after delete, got %+v", afterDelete.Mentions)
	}
	if !afterDelete.Mentions[0].Deleted || afterDelete.Mentions[0].Label != "pve-primary" || afterDelete.Mentions[0].DetailURL != "" {
		t.Fatalf("expected deleted node mention with last-known label pve-primary, got %+v", afterDelete.Mentions[0])
	}
	if !afterDelete.Mentions[1].Deleted || afterDelete.Mentions[1].Label != "Storage Guide" || afterDelete.Mentions[1].DetailURL != "" {
		t.Fatalf("expected deleted page mention with last-known label Storage Guide, got %+v", afterDelete.Mentions[1])
	}

	// Editing a Page to remove a Mention removes it from Backlinks.
	keepPageRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title": "Keep Page",
		"slug":  "keep-page",
	}, cookie)
	var keepPage wikiPageResponse
	_ = json.Unmarshal(keepPageRec.Body.Bytes(), &keepPage)

	_ = patchJSON(t, handler, "/api/v1/wiki/pages/"+sourcePage.ID, map[string]any{
		"body": "Links to [[page:" + keepPage.ID + "|Keep Page]].",
	}, cookie)
	blBefore := getRequest(t, handler, "/api/v1/wiki/pages/"+keepPage.ID+"/backlinks", "", cookie)
	_ = json.Unmarshal(blBefore.Body.Bytes(), &blPayload)
	if len(blPayload.Pages) != 1 {
		t.Fatalf("expected 1 backlink before removal, got %+v", blPayload.Pages)
	}

	_ = patchJSON(t, handler, "/api/v1/wiki/pages/"+sourcePage.ID, map[string]any{
		"body": "No mentions anymore.\n\nExample inline `[[page:" + keepPage.ID + "|stale]]` and fenced:\n```\n[[page:" + keepPage.ID + "|stale]]\n```",
	}, cookie)
	blAfter := getRequest(t, handler, "/api/v1/wiki/pages/"+keepPage.ID+"/backlinks", "", cookie)
	_ = json.Unmarshal(blAfter.Body.Bytes(), &blPayload)
	if len(blPayload.Pages) != 0 {
		t.Fatalf("expected 0 backlinks after removing prose mentions (code spans must be ignored), got %+v", blPayload.Pages)
	}
	codeOnlyRec := getRequest(t, handler, "/api/v1/wiki/pages/"+sourcePage.ID, "", cookie)
	var codeOnly wikiPageResponse
	_ = json.Unmarshal(codeOnlyRec.Body.Bytes(), &codeOnly)
	if len(codeOnly.Mentions) != 0 {
		t.Fatalf("expected 0 resolved mentions for code-only tokens, got %+v", codeOnly.Mentions)
	}
	if !strings.Contains(codeOnly.Body, "`[[page:"+keepPage.ID+"|stale]]`") {
		t.Fatalf("expected inline code mention token to stay untouched, got %q", codeOnly.Body)
	}
}

func TestWikiMentionAutocompleteAcrossNodesAndPages(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	if rec := getRequest(t, handler, "/api/v1/wiki/mentions/autocomplete?q=media", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated autocomplete: expected 401, got %d", rec.Code)
	}

	// Create parent + child Node and nested Wiki Page.
	hostRec := postJSON(t, handler, "/api/v1/nodes", map[string]any{
		"name":      "pve01",
		"node_type": "bare_metal",
		"status":    "active",
	}, cookie)
	var host struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(hostRec.Body.Bytes(), &host)

	vmRec := postJSON(t, handler, "/api/v1/nodes", map[string]any{
		"name":           "vm-media",
		"node_type":      "vm",
		"status":         "active",
		"parent_node_id": host.ID,
	}, cookie)
	var vm struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(vmRec.Body.Bytes(), &vm)

	guidesRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title": "Guides",
		"slug":  "guides",
	}, cookie)
	var guides wikiPageResponse
	_ = json.Unmarshal(guidesRec.Body.Bytes(), &guides)

	mediaPageRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title":          "Media Stack",
		"slug":           "media-stack",
		"parent_page_id": guides.ID,
	}, cookie)
	var mediaPage wikiPageResponse
	_ = json.Unmarshal(mediaPageRec.Body.Bytes(), &mediaPage)

	acRec := getRequest(t, handler, "/api/v1/wiki/mentions/autocomplete?q=media", "", cookie)
	if acRec.Code != http.StatusOK {
		t.Fatalf("GET autocomplete: expected 200, got %d: %s", acRec.Code, acRec.Body.String())
	}
	var acPayload struct {
		Query   string `json:"query"`
		Results []struct {
			Type      string `json:"type"`
			ID        string `json:"id"`
			Label     string `json:"label"`
			DetailURL string `json:"detail_url"`
			Context   string `json:"context"`
		} `json:"results"`
	}
	if err := json.Unmarshal(acRec.Body.Bytes(), &acPayload); err != nil {
		t.Fatalf("decode autocomplete: %v", err)
	}
	if len(acPayload.Results) != 2 {
		t.Fatalf("expected 2 results for 'media' (node + page), got %+v", acPayload.Results)
	}

	var foundNode, foundPage bool
	for _, r := range acPayload.Results {
		if r.Type == "node" && r.ID == vm.ID && r.Label == "vm-media" && r.Context == "pve01" && r.DetailURL == "/nodes/"+vm.ID {
			foundNode = true
		}
		if r.Type == "page" && r.ID == mediaPage.ID && r.Label == "Media Stack" && r.Context == "/guides/media-stack" && r.DetailURL == "/wiki/guides/media-stack" {
			foundPage = true
		}
	}
	if !foundNode || !foundPage {
		t.Fatalf("expected both node vm-media (context pve01) and page Media Stack (context /guides/media-stack), got %+v", acPayload.Results)
	}
}

func TestWikiMentionsEveryEntityTypeAutocompleteResolutionAndDeletion(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	mustCreateID := func(path string, body map[string]any) string {
		t.Helper()
		rec := postJSON(t, handler, path, body, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("POST %s: expected 201, got %d: %s", path, rec.Code, rec.Body.String())
		}
		var out struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.ID == "" {
			t.Fatalf("POST %s: decode id failed (%v): %s", path, err, rec.Body.String())
		}
		return out.ID
	}

	// Create one Entity of every type (plus a second Proxy Route with the same hostname
	// on a different target to verify context disambiguation in autocomplete).
	nodeID := mustCreateID("/api/v1/nodes", map[string]any{
		"name":      "pve01",
		"node_type": "bare_metal",
		"status":    "active",
	})
	subnetID := mustCreateID("/api/v1/subnets", map[string]any{
		"name":    "Management",
		"cidr":    "10.0.10.0/24",
		"vlan_id": 10,
	})
	ipID := mustCreateID("/api/v1/ip-allocations", map[string]any{
		"subnet_id":       subnetID,
		"address":         "10.0.10.20",
		"allocation_type": "static",
		"status":          "active",
		"node_id":         nodeID,
	})
	serviceID := mustCreateID("/api/v1/services", map[string]any{
		"name":             "ssh",
		"node_id":          nodeID,
		"ip_allocation_id": ipID,
		"port":             22,
		"protocol":         "tcp",
		"status":           "active",
	})
	dnsZoneID := mustCreateID("/api/v1/dns/zones", map[string]any{
		"name":        "lab.internal",
		"default_ttl": 300,
	})
	dnsRecordID := mustCreateID("/api/v1/dns/records", map[string]any{
		"zone_id":     dnsZoneID,
		"record_type": "A",
		"name":        "pve01",
		"value":       "10.0.10.20",
		"managed":     true,
	})
	proxyRouteID := mustCreateID("/api/v1/proxy-routes", map[string]any{
		"hostname":     "app.lab.internal",
		"upstream_url": "http://10.0.10.20:8080",
		"target_id":    "caddy-edge",
		"tls_mode":     "auto",
		"enabled":      true,
	})
	proxyRouteAltID := mustCreateID("/api/v1/proxy-routes", map[string]any{
		"hostname":     "app.lab.internal",
		"upstream_url": "http://10.0.10.21:8080",
		"target_id":    "caddy-lan",
		"tls_mode":     "internal",
		"enabled":      true,
	})
	autoTargetID := mustCreateID("/api/v1/automation/targets", map[string]any{
		"name":          "caddy-edge",
		"provider_type": "caddy",
		"config": map[string]any{
			"delivery_mode": "local_file",
			"file_path":     "/tmp/Caddyfile",
		},
	})

	type expectedEntity struct {
		mentionType string
		id          string
		query       string
		wantLabel   string
		wantURL     string
		wantCtxSub  string
		deletePath  string
	}

	cases := []expectedEntity{
		{
			mentionType: "subnet",
			id:          subnetID,
			query:       "Management",
			wantLabel:   "Management",
			wantURL:     "/networks/" + subnetID,
			wantCtxSub:  "10.0.10.0/24",
			deletePath:  "/api/v1/subnets/" + subnetID,
		},
		{
			mentionType: "ip",
			id:          ipID,
			query:       "10.0.10.20",
			wantLabel:   "10.0.10.20 (Management)",
			wantURL:     "/ip-allocations/" + ipID,
			wantCtxSub:  "pve01",
			deletePath:  "/api/v1/ip-allocations/" + ipID,
		},
		{
			mentionType: "service",
			id:          serviceID,
			query:       "ssh",
			wantLabel:   "pve01 / ssh",
			wantURL:     "/services/" + serviceID,
			wantCtxSub:  "tcp/22",
			deletePath:  "/api/v1/services/" + serviceID,
		},
		{
			mentionType: "dns_zone",
			id:          dnsZoneID,
			query:       "lab.internal",
			wantLabel:   "lab.internal",
			wantURL:     "/dns/" + dnsZoneID,
			wantCtxSub:  "TTL 300s",
			deletePath:  "/api/v1/dns/zones/" + dnsZoneID,
		},
		{
			mentionType: "dns_record",
			id:          dnsRecordID,
			query:       "pve01.lab.internal",
			wantLabel:   "A pve01.lab.internal",
			wantURL:     "/dns?tab=records&record=" + dnsRecordID,
			wantCtxSub:  "10.0.10.20",
			deletePath:  "/api/v1/dns/records/" + dnsRecordID,
		},
		{
			mentionType: "proxy_route",
			id:          proxyRouteID,
			query:       "app.lab.internal",
			wantLabel:   "app.lab.internal",
			wantURL:     "/proxy-routes?route=" + proxyRouteID,
			wantCtxSub:  "caddy-edge",
			deletePath:  "/api/v1/proxy-routes/" + proxyRouteID,
		},
		{
			mentionType: "automation_target",
			id:          autoTargetID,
			query:       "caddy-edge",
			wantLabel:   "caddy-edge",
			wantURL:     "/targets?target=" + autoTargetID,
			wantCtxSub:  "caddy",
			deletePath:  "/api/v1/automation/targets/" + autoTargetID,
		},
	}

	// 1. Autocomplete finds every newly registered Entity type with expected label, URL, and context.
	for _, tc := range cases {
		acRec := getRequest(t, handler, "/api/v1/wiki/mentions/autocomplete?q="+tc.query+"&limit=25", "", cookie)
		if acRec.Code != http.StatusOK {
			t.Fatalf("autocomplete %s (%q): expected 200, got %d: %s", tc.mentionType, tc.query, acRec.Code, acRec.Body.String())
		}
		var acPayload struct {
			Results []struct {
				Type      string `json:"type"`
				ID        string `json:"id"`
				Label     string `json:"label"`
				DetailURL string `json:"detail_url"`
				Context   string `json:"context"`
			} `json:"results"`
		}
		if err := json.Unmarshal(acRec.Body.Bytes(), &acPayload); err != nil {
			t.Fatalf("decode autocomplete for %s: %v", tc.mentionType, err)
		}
		found := false
		for _, r := range acPayload.Results {
			if r.Type == tc.mentionType && r.ID == tc.id {
				found = true
				if r.Label != tc.wantLabel {
					t.Errorf("autocomplete %s label: got %q, want %q", tc.mentionType, r.Label, tc.wantLabel)
				}
				if r.DetailURL != tc.wantURL {
					t.Errorf("autocomplete %s detail_url: got %q, want %q", tc.mentionType, r.DetailURL, tc.wantURL)
				}
				if !strings.Contains(r.Context, tc.wantCtxSub) {
					t.Errorf("autocomplete %s context: got %q, want substring %q", tc.mentionType, r.Context, tc.wantCtxSub)
				}
				break
			}
		}
		if !found {
			t.Fatalf("autocomplete %s (%q): did not find id %s in %+v", tc.mentionType, tc.query, tc.id, acPayload.Results)
		}
	}

	// Verify disambiguating context when two Proxy Routes share the exact same hostname label.
	dupAC := getRequest(t, handler, "/api/v1/wiki/mentions/autocomplete?q=app.lab.internal&limit=25", "", cookie)
	var dupPayload struct {
		Results []struct {
			Type    string `json:"type"`
			ID      string `json:"id"`
			Label   string `json:"label"`
			Context string `json:"context"`
		} `json:"results"`
	}
	_ = json.Unmarshal(dupAC.Body.Bytes(), &dupPayload)
	ctxByRouteID := map[string]string{}
	for _, r := range dupPayload.Results {
		if r.Type == "proxy_route" {
			ctxByRouteID[r.ID] = r.Context
		}
	}
	if ctxByRouteID[proxyRouteID] == "" || ctxByRouteID[proxyRouteAltID] == "" || ctxByRouteID[proxyRouteID] == ctxByRouteID[proxyRouteAltID] {
		t.Fatalf("expected distinct disambiguating contexts for duplicate hostname proxy routes, got %+v", ctxByRouteID)
	}

	// 2. Create a Wiki Page mentioning every newly registered Entity type with stale labels.
	// Saving must refresh all live labels and resolve each target with its detail URL.
	var bodyParts []string
	for _, tc := range cases {
		bodyParts = append(bodyParts, "[["+tc.mentionType+":"+tc.id+"|stale-"+tc.mentionType+"]]")
	}
	pageRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title": "Lab Topology",
		"slug":  "lab-topology",
		"body":  strings.Join(bodyParts, " "),
	}, cookie)
	if pageRec.Code != http.StatusCreated {
		t.Fatalf("create page: expected 201, got %d: %s", pageRec.Code, pageRec.Body.String())
	}
	var page wikiPageResponse
	_ = json.Unmarshal(pageRec.Body.Bytes(), &page)

	resolvedByKey := make(map[string]struct {
		Label     string
		DetailURL string
		Deleted   bool
	}, len(page.Mentions))
	for _, m := range page.Mentions {
		resolvedByKey[m.Type+":"+m.ID] = struct {
			Label     string
			DetailURL string
			Deleted   bool
		}{Label: m.Label, DetailURL: m.DetailURL, Deleted: m.Deleted}
	}
	for _, tc := range cases {
		wantToken := "[[" + tc.mentionType + ":" + tc.id + "|" + tc.wantLabel + "]]"
		if !strings.Contains(page.Body, wantToken) {
			t.Errorf("expected refreshed mention token %q in body, got %q", wantToken, page.Body)
		}
		got, ok := resolvedByKey[tc.mentionType+":"+tc.id]
		if !ok {
			t.Errorf("missing resolved mention for %s:%s", tc.mentionType, tc.id)
			continue
		}
		if got.Deleted || got.Label != tc.wantLabel || got.DetailURL != tc.wantURL {
			t.Errorf("resolved %s: got %+v, want label=%q url=%q deleted=false", tc.mentionType, got, tc.wantLabel, tc.wantURL)
		}
	}

	// 3. Delete every newly registered Entity (children before parents so FKs allow clean deletion)
	// and verify each Mention stays in the Page body and resolves as deleted=true with last-known label.
	deleteOrder := []string{
		"/api/v1/proxy-routes/" + proxyRouteID,
		"/api/v1/dns/records/" + dnsRecordID,
		"/api/v1/dns/zones/" + dnsZoneID,
		"/api/v1/services/" + serviceID,
		"/api/v1/ip-allocations/" + ipID,
		"/api/v1/subnets/" + subnetID,
		"/api/v1/automation/targets/" + autoTargetID,
	}
	for _, delPath := range deleteOrder {
		delRec := deleteRequest(t, handler, delPath, "", cookie)
		if delRec.Code != http.StatusNoContent {
			t.Fatalf("DELETE %s: expected 204, got %d: %s", delPath, delRec.Code, delRec.Body.String())
		}
	}

	afterDelRec := getRequest(t, handler, "/api/v1/wiki/pages/"+page.ID, "", cookie)
	if afterDelRec.Code != http.StatusOK {
		t.Fatalf("GET page after deletes: expected 200, got %d: %s", afterDelRec.Code, afterDelRec.Body.String())
	}
	var afterDel wikiPageResponse
	_ = json.Unmarshal(afterDelRec.Body.Bytes(), &afterDel)

	deletedByKey := make(map[string]struct {
		Label     string
		DetailURL string
		Deleted   bool
	}, len(afterDel.Mentions))
	for _, m := range afterDel.Mentions {
		deletedByKey[m.Type+":"+m.ID] = struct {
			Label     string
			DetailURL string
			Deleted   bool
		}{Label: m.Label, DetailURL: m.DetailURL, Deleted: m.Deleted}
	}
	for _, tc := range cases {
		got, ok := deletedByKey[tc.mentionType+":"+tc.id]
		if !ok {
			t.Errorf("missing deleted mention for %s:%s", tc.mentionType, tc.id)
			continue
		}
		if !got.Deleted || got.Label != tc.wantLabel || got.DetailURL != "" {
			t.Errorf("deleted %s: got %+v, want deleted=true label=%q detail_url=''", tc.mentionType, got, tc.wantLabel)
		}
	}
}

func TestWikiEntityBacklinksAndDelete(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	// Unauthenticated request returns 401.
	if rec := getRequest(t, handler, "/api/v1/wiki/backlinks/node/some-id", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated backlinks: expected 401, got %d", rec.Code)
	}

	// Unknown mentionable type returns 422.
	if rec := getRequest(t, handler, "/api/v1/wiki/backlinks/unknown_type/some-id", "", cookie); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown type backlinks: expected 422, got %d: %s", rec.Code, rec.Body.String())
	}

	// Non-existent entity ID for a registered type returns 404.
	if rec := getRequest(t, handler, "/api/v1/wiki/backlinks/node/does-not-exist", "", cookie); rec.Code != http.StatusNotFound {
		t.Fatalf("missing entity backlinks: expected 404, got %d: %s", rec.Code, rec.Body.String())
	}

	mustCreateID := func(path string, body map[string]any) string {
		t.Helper()
		rec := postJSON(t, handler, path, body, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("POST %s: expected 201, got %d: %s", path, rec.Code, rec.Body.String())
		}
		var out struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.ID == "" {
			t.Fatalf("POST %s: invalid id response %q: %v", path, rec.Body.String(), err)
		}
		return out.ID
	}

	// Create several Entity types.
	nodeID := mustCreateID("/api/v1/nodes", map[string]any{
		"name":      "pve-core",
		"node_type": "bare_metal",
		"status":    "active",
	})
	unmentionedNodeID := mustCreateID("/api/v1/nodes", map[string]any{
		"name":      "pve-spare",
		"node_type": "bare_metal",
		"status":    "active",
		// Notes containing mention-like syntax must stay plain Markdown and never create Backlinks.
		"notes": "Spares for [[node:" + nodeID + "|pve-core]]",
	})
	subnetID := mustCreateID("/api/v1/subnets", map[string]any{
		"name": "Lab LAN",
		"cidr": "10.30.0.0/24",
	})
	serviceID := mustCreateID("/api/v1/services", map[string]any{
		"node_id":  nodeID,
		"name":     "Grafana",
		"protocol": "https",
		"port":     3000,
	})
	zoneID := mustCreateID("/api/v1/dns/zones", map[string]any{
		"name":        "lab.internal",
		"default_ttl": 300,
	})
	dnsRecordID := mustCreateID("/api/v1/dns/records", map[string]any{
		"zone_id":     zoneID,
		"name":        "grafana",
		"record_type": "A",
		"value":       "10.30.0.10",
		"managed":     true,
	})
	proxyRouteID := mustCreateID("/api/v1/proxy-routes", map[string]any{
		"hostname":     "grafana.lab.internal",
		"upstream_url": "http://10.30.0.10:3000",
		"tls_mode":     "auto",
		"enabled":      true,
	})

	// Create a parent Page and two Pages mentioning the Entities.
	opsID := mustCreateID("/api/v1/wiki/pages", map[string]any{
		"title": "Operations",
		"slug":  "operations",
	})
	runbookID := mustCreateID("/api/v1/wiki/pages", map[string]any{
		"title":          "Monitoring Runbook",
		"slug":           "monitoring-runbook",
		"parent_page_id": opsID,
		"body": strings.Join([]string{
			"Host: [[node:" + nodeID + "|pve-core]]",
			"Service: [[service:" + serviceID + "|Grafana]]",
			"DNS: [[dns_record:" + dnsRecordID + "|A grafana.lab.internal]]",
			"Proxy: [[proxy_route:" + proxyRouteID + "|grafana.lab.internal]]",
		}, "\n"),
	})
	archID := mustCreateID("/api/v1/wiki/pages", map[string]any{
		"title": "Architecture Overview",
		"slug":  "architecture-overview",
		"body":  "Core node [[node:" + nodeID + "|pve-core]] lives on [[subnet:" + subnetID + "|Lab LAN]].",
	})

	type backlinkSummary struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Path  string `json:"path"`
	}
	getBacklinks := func(targetType, targetID string) []backlinkSummary {
		t.Helper()
		rec := getRequest(t, handler, "/api/v1/wiki/backlinks/"+targetType+"/"+targetID, "", cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET backlinks %s/%s: expected 200, got %d: %s", targetType, targetID, rec.Code, rec.Body.String())
		}
		var payload struct {
			Pages []backlinkSummary `json:"pages"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode backlinks: %v", err)
		}
		return payload.Pages
	}

	// Node has 2 backlinks sorted alphabetically by title (Architecture Overview, Monitoring Runbook).
	// Notes on unmentionedNodeID must NOT contribute a backlink.
	nodeBL := getBacklinks("node", nodeID)
	if len(nodeBL) != 2 {
		t.Fatalf("node backlinks: expected 2, got %+v", nodeBL)
	}
	if nodeBL[0].ID != archID || nodeBL[0].Path != "architecture-overview" {
		t.Fatalf("node backlinks[0]: unexpected %+v", nodeBL[0])
	}
	if nodeBL[1].ID != runbookID || nodeBL[1].Path != "operations/monitoring-runbook" {
		t.Fatalf("node backlinks[1]: unexpected %+v", nodeBL[1])
	}

	// Unmentioned node has 0 backlinks.
	if emptyBL := getBacklinks("node", unmentionedNodeID); len(emptyBL) != 0 {
		t.Fatalf("unmentioned node backlinks: expected 0, got %+v", emptyBL)
	}

	// Subnet, Service, DNS Record, Proxy Route each report their mentioning Page.
	for _, tc := range []struct {
		targetType string
		targetID   string
		wantPageID string
	}{
		{"subnet", subnetID, archID},
		{"service", serviceID, runbookID},
		{"dns_record", dnsRecordID, runbookID},
		{"proxy_route", proxyRouteID, runbookID},
	} {
		bl := getBacklinks(tc.targetType, tc.targetID)
		if len(bl) != 1 || bl[0].ID != tc.wantPageID {
			t.Errorf("%s/%s backlinks: expected [%s], got %+v", tc.targetType, tc.targetID, tc.wantPageID, bl)
		}
	}

	// Deleting a mentioned Entity succeeds (not blocked by Backlinks) and leaves the Mention reported as deleted.
	if delRec := deleteRequest(t, handler, "/api/v1/proxy-routes/"+proxyRouteID, "", cookie); delRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE proxy route: expected 204, got %d: %s", delRec.Code, delRec.Body.String())
	}

	pageRec := getRequest(t, handler, "/api/v1/wiki/pages/"+runbookID, "", cookie)
	if pageRec.Code != http.StatusOK {
		t.Fatalf("GET runbook after proxy route delete: expected 200, got %d: %s", pageRec.Code, pageRec.Body.String())
	}
	var runbook wikiPageResponse
	_ = json.Unmarshal(pageRec.Body.Bytes(), &runbook)
	var foundProxy bool
	for _, m := range runbook.Mentions {
		if m.Type == "proxy_route" && m.ID == proxyRouteID {
			foundProxy = true
			if !m.Deleted || m.Label != "grafana.lab.internal" || m.DetailURL != "" {
				t.Fatalf("expected deleted proxy_route mention with last-known label, got %+v", m)
			}
		}
	}
	if !foundProxy {
		t.Fatalf("expected proxy_route mention to remain in page mentions after delete, got %+v", runbook.Mentions)
	}
}

func TestWikiFullTextSearchAndGlobalSearch(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	if rec := getRequest(t, handler, "/api/v1/wiki/pages/search?q=truenas", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/wiki/pages/search without auth: expected 401, got %d", rec.Code)
	}

	// Create a hierarchy of Pages to test title/body matching, prefix matching, ranking,
	// Path resolution, snippets, and update/delete index sync.
	storageRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title": "Storage",
		"body":  "Overview of lab storage arrays and ZFS replication.",
	}, cookie)
	if storageRec.Code != http.StatusCreated {
		t.Fatalf("create storage page: %d %s", storageRec.Code, storageRec.Body.String())
	}
	var storagePage wikiPageResponse
	_ = json.Unmarshal(storageRec.Body.Bytes(), &storagePage)

	titleMatchRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title":          "TrueNAS Scale Guide",
		"body":           "Pool layout, scrub schedule, and SMART alerting.",
		"parent_page_id": storagePage.ID,
	}, cookie)
	if titleMatchRec.Code != http.StatusCreated {
		t.Fatalf("create title match page: %d %s", titleMatchRec.Code, titleMatchRec.Body.String())
	}
	var titleMatchPage wikiPageResponse
	_ = json.Unmarshal(titleMatchRec.Body.Bytes(), &titleMatchPage)

	bodyMatchRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title": "Weekly Backup Checklist",
		"body":  "Verify snapshots replicate nightly to TrueNAS over WireGuard with zfs send.",
	}, cookie)
	if bodyMatchRec.Code != http.StatusCreated {
		t.Fatalf("create body match page: %d %s", bodyMatchRec.Code, bodyMatchRec.Body.String())
	}
	var bodyMatchPage wikiPageResponse
	_ = json.Unmarshal(bodyMatchRec.Body.Bytes(), &bodyMatchPage)

	type wikiSearchHit struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Path    string `json:"path"`
		Snippet string `json:"snippet"`
	}
	type wikiSearchResp struct {
		Query   string          `json:"query"`
		Results []wikiSearchHit `json:"results"`
	}

	searchWiki := func(q string) wikiSearchResp {
		t.Helper()
		rec := getRequest(t, handler, "/api/v1/wiki/pages/search?q="+url.QueryEscape(q), "", cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/wiki/pages/search?q=%q: expected 200, got %d: %s", q, rec.Code, rec.Body.String())
		}
		var out wikiSearchResp
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode wiki search response: %v", err)
		}
		return out
	}

	// Prefix matching ("trueN" finds "TrueNAS") + ranking (title match beats body match) + Path + highlighted snippet.
	prefixRes := searchWiki("trueN")
	if len(prefixRes.Results) != 2 {
		t.Fatalf("expected 2 results for prefix 'trueN', got %+v", prefixRes.Results)
	}
	if prefixRes.Results[0].ID != titleMatchPage.ID {
		t.Fatalf("expected title match (%s) ranked first ahead of body match (%s), got %+v", titleMatchPage.ID, bodyMatchPage.ID, prefixRes.Results)
	}
	if prefixRes.Results[0].Title != "TrueNAS Scale Guide" || prefixRes.Results[0].Path != "storage/truenas-scale-guide" {
		t.Fatalf("unexpected first hit metadata: %+v", prefixRes.Results[0])
	}
	if !strings.Contains(prefixRes.Results[0].Snippet, "<mark>TrueNAS</mark>") {
		t.Fatalf("expected highlighted <mark>TrueNAS</mark> in first snippet, got %q", prefixRes.Results[0].Snippet)
	}
	if prefixRes.Results[1].ID != bodyMatchPage.ID || prefixRes.Results[1].Path != "weekly-backup-checklist" {
		t.Fatalf("unexpected second hit: %+v", prefixRes.Results[1])
	}
	if !strings.Contains(prefixRes.Results[1].Snippet, "<mark>TrueNAS</mark>") {
		t.Fatalf("expected highlighted <mark>TrueNAS</mark> in body snippet, got %q", prefixRes.Results[1].Snippet)
	}

	// Body-only match returns highlighted body snippet.
	bodyRes := searchWiki("WireGuard")
	if len(bodyRes.Results) != 1 || bodyRes.Results[0].ID != bodyMatchPage.ID {
		t.Fatalf("expected only backup checklist for 'WireGuard', got %+v", bodyRes.Results)
	}
	if !strings.Contains(bodyRes.Results[0].Snippet, "<mark>WireGuard</mark>") {
		t.Fatalf("expected highlighted <mark>WireGuard</mark> in snippet, got %q", bodyRes.Results[0].Snippet)
	}

	// Malformed inputs (unbalanced quotes, bare FTS operators, punctuation, column syntax, empty) do not 500.
	for _, bad := range []string{
		"",
		"   ",
		`"unbalanced quote`,
		`"TrueNAS`,
		"AND",
		"OR NOT NEAR",
		"title:TrueNAS",
		"*** --- () {} ^",
		`TrueNAS" OR (`,
	} {
		rec := getRequest(t, handler, "/api/v1/wiki/pages/search?q="+url.QueryEscape(bad), "", cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("malformed query %q: expected 200, got %d: %s", bad, rec.Code, rec.Body.String())
		}
	}

	// Global search includes Pages group (id, title, path) and counts them in total.
	globalRec := getRequest(t, handler, "/api/v1/search?q="+url.QueryEscape("trueN"), "", cookie)
	if globalRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/search?q=trueN: expected 200, got %d: %s", globalRec.Code, globalRec.Body.String())
	}
	var globalOut struct {
		Query string `json:"query"`
		Total int    `json:"total"`
		Pages []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Path  string `json:"path"`
		} `json:"pages"`
	}
	if err := json.Unmarshal(globalRec.Body.Bytes(), &globalOut); err != nil {
		t.Fatalf("decode global search response: %v", err)
	}
	if len(globalOut.Pages) != 2 {
		t.Fatalf("expected 2 pages in global search, got %+v", globalOut.Pages)
	}
	if globalOut.Pages[0].ID != titleMatchPage.ID || globalOut.Pages[0].Title != "TrueNAS Scale Guide" || globalOut.Pages[0].Path != "storage/truenas-scale-guide" {
		t.Fatalf("unexpected first global search page hit: %+v", globalOut.Pages[0])
	}
	if globalOut.Total < 2 {
		t.Fatalf("expected global search total >= 2, got %d", globalOut.Total)
	}

	// Index sync on update: replacing "WireGuard" with "Tailscale" removes old match and adds new match.
	patchRec := patchJSON(t, handler, "/api/v1/wiki/pages/"+bodyMatchPage.ID, map[string]any{
		"body": "Verify snapshots replicate nightly to TrueNAS over Tailscale mesh.",
	}, cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH body match page: %d %s", patchRec.Code, patchRec.Body.String())
	}
	if afterUpdateOld := searchWiki("WireGuard"); len(afterUpdateOld.Results) != 0 {
		t.Fatalf("expected 0 results for removed term 'WireGuard' after update, got %+v", afterUpdateOld.Results)
	}
	if afterUpdateNew := searchWiki("Tailscale"); len(afterUpdateNew.Results) != 1 || afterUpdateNew.Results[0].ID != bodyMatchPage.ID {
		t.Fatalf("expected updated page to match 'Tailscale', got %+v", afterUpdateNew.Results)
	}

	// Index sync on delete: deleting a Page removes it from search results.
	delRec := deleteRequest(t, handler, "/api/v1/wiki/pages/"+bodyMatchPage.ID, "", cookie)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE body match page: %d %s", delRec.Code, delRec.Body.String())
	}
	if afterDelete := searchWiki("Tailscale"); len(afterDelete.Results) != 0 {
		t.Fatalf("expected 0 results for deleted page, got %+v", afterDelete.Results)
	}
	if afterDeleteTrueNAS := searchWiki("trueN"); len(afterDeleteTrueNAS.Results) != 1 || afterDeleteTrueNAS.Results[0].ID != titleMatchPage.ID {
		t.Fatalf("expected only surviving TrueNAS page after delete, got %+v", afterDeleteTrueNAS.Results)
	}
}

func TestWikiPageTagsAndFiltering(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	createTag := func(name, color string) string {
		t.Helper()
		rec := postJSON(t, handler, "/api/v1/tags", map[string]any{
			"name":  name,
			"color": color,
		}, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create tag %s: %d %s", name, rec.Code, rec.Body.String())
		}
		var out struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.ID
	}

	tagNetwork := createTag("Network", "#4c8fd6")
	tagRunbook := createTag("Runbook", "#2ea043")
	tagStorage := createTag("Storage", "#d29922")

	// Unknown tag ID is rejected with 422.
	if badRec := postJSON(t, handler, "/api/v1/wiki/pages", map[string]any{
		"title":   "Invalid Tag Page",
		"tag_ids": []string{"nonexistent-tag-id"},
	}, cookie); badRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("create page with unknown tag: expected 422, got %d: %s", badRec.Code, badRec.Body.String())
	}

	type tagRef struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Slug  string `json:"slug"`
		Color string `json:"color"`
	}
	type taggedPageResp struct {
		ID   string   `json:"id"`
		Path string   `json:"path"`
		Tags []tagRef `json:"tags"`
	}

	createPage := func(body map[string]any) taggedPageResp {
		t.Helper()
		rec := postJSON(t, handler, "/api/v1/wiki/pages", body, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create page: %d %s", rec.Code, rec.Body.String())
		}
		var out taggedPageResp
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode page: %v", err)
		}
		return out
	}

	// Hierarchy:
	// - Infrastructure (untagged ancestor)
	//   - VLAN Guide (Network, Runbook)
	//   - Switch Cabling (Network)
	// - Storage Notes (Storage)
	infra := createPage(map[string]any{
		"title": "Infrastructure",
		"body":  "Root infrastructure section.",
	})
	if len(infra.Tags) != 0 {
		t.Fatalf("expected 0 tags on untagged page, got %+v", infra.Tags)
	}

	vlanGuide := createPage(map[string]any{
		"title":          "VLAN Guide",
		"body":           "VLAN 30 trunking runbook.",
		"parent_page_id": infra.ID,
		"tag_ids":        []string{tagNetwork, tagRunbook},
	})
	if len(vlanGuide.Tags) != 2 {
		t.Fatalf("expected 2 tags on vlanGuide, got %+v", vlanGuide.Tags)
	}

	switchCabling := createPage(map[string]any{
		"title":          "Switch Cabling",
		"body":           "Patch panel mapping.",
		"parent_page_id": infra.ID,
		"tag_ids":        []string{tagNetwork},
	})

	storageNotes := createPage(map[string]any{
		"title":   "Storage Notes",
		"body":    "ZFS pool notes.",
		"tag_ids": []string{tagStorage},
	})

	// Omitting tag_ids on PATCH preserves existing tags.
	patchTitleRec := patchJSON(t, handler, "/api/v1/wiki/pages/"+vlanGuide.ID, map[string]any{
		"body": "Updated VLAN 30 trunking runbook.",
	}, cookie)
	if patchTitleRec.Code != http.StatusOK {
		t.Fatalf("patch vlanGuide body: %d %s", patchTitleRec.Code, patchTitleRec.Body.String())
	}
	var vlanAfterBodyPatch taggedPageResp
	_ = json.Unmarshal(patchTitleRec.Body.Bytes(), &vlanAfterBodyPatch)
	if len(vlanAfterBodyPatch.Tags) != 2 {
		t.Fatalf("expected tags preserved when tag_ids omitted, got %+v", vlanAfterBodyPatch.Tags)
	}

	// Filtering tree by single tag (Network) keeps untagged ancestor Infrastructure,
	// includes VLAN Guide and Switch Cabling, and excludes Storage Notes.
	type treeNode struct {
		ID       string     `json:"id"`
		Title    string     `json:"title"`
		Tags     []tagRef   `json:"tags"`
		Children []treeNode `json:"children"`
	}
	getTree := func(query string) []treeNode {
		t.Helper()
		rec := getRequest(t, handler, "/api/v1/wiki/pages/tree"+query, "", cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/wiki/pages/tree%s: %d %s", query, rec.Code, rec.Body.String())
		}
		var out struct {
			Roots []treeNode `json:"roots"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode tree: %v", err)
		}
		return out.Roots
	}

	netTree := getTree("?tag_id=" + url.QueryEscape(tagNetwork))
	if len(netTree) != 1 || netTree[0].ID != infra.ID {
		t.Fatalf("expected only Infrastructure ancestor root for Network tag, got %+v", netTree)
	}
	if len(netTree[0].Children) != 2 {
		t.Fatalf("expected 2 Network-tagged children under Infrastructure, got %+v", netTree[0].Children)
	}

	// Multi-tag filter (Network + Runbook) keeps Infrastructure ancestor and only VLAN Guide.
	multiTree := getTree("?tag_id=" + url.QueryEscape(tagNetwork) + "&tag_id=" + url.QueryEscape(tagRunbook))
	if len(multiTree) != 1 || multiTree[0].ID != infra.ID || len(multiTree[0].Children) != 1 || multiTree[0].Children[0].ID != vlanGuide.ID {
		t.Fatalf("expected Infrastructure -> VLAN Guide for multi-tag filter, got %+v", multiTree)
	}

	// Recently updated list filtering by single and multiple tags.
	getRecent := func(query string) []taggedPageResp {
		t.Helper()
		rec := getRequest(t, handler, "/api/v1/wiki/pages/recent"+query, "", cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/wiki/pages/recent%s: %d %s", query, rec.Code, rec.Body.String())
		}
		var out struct {
			Pages []taggedPageResp `json:"pages"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode recent: %v", err)
		}
		return out.Pages
	}

	recentNet := getRecent("?tag_id=" + url.QueryEscape(tagNetwork))
	if len(recentNet) != 2 {
		t.Fatalf("expected 2 recent pages for Network tag, got %+v", recentNet)
	}
	recentMulti := getRecent("?tag_id=" + url.QueryEscape(tagNetwork) + "&tag_id=" + url.QueryEscape(tagRunbook))
	if len(recentMulti) != 1 || recentMulti[0].ID != vlanGuide.ID {
		t.Fatalf("expected only VLAN Guide in multi-tag recent list, got %+v", recentMulti)
	}

	// Removing a tag via PATCH updates the Page's tags and filter results.
	removeTagRec := patchJSON(t, handler, "/api/v1/wiki/pages/"+vlanGuide.ID, map[string]any{
		"tag_ids": []string{tagRunbook},
	}, cookie)
	if removeTagRec.Code != http.StatusOK {
		t.Fatalf("patch vlanGuide remove Network tag: %d %s", removeTagRec.Code, removeTagRec.Body.String())
	}
	var vlanAfterRemove taggedPageResp
	_ = json.Unmarshal(removeTagRec.Body.Bytes(), &vlanAfterRemove)
	if len(vlanAfterRemove.Tags) != 1 || vlanAfterRemove.Tags[0].ID != tagRunbook {
		t.Fatalf("expected only Runbook tag remaining on vlanGuide, got %+v", vlanAfterRemove.Tags)
	}
	if afterRemoveMulti := getRecent("?tag_id=" + url.QueryEscape(tagNetwork) + "&tag_id=" + url.QueryEscape(tagRunbook)); len(afterRemoveMulti) != 0 {
		t.Fatalf("expected 0 pages after removing Network tag, got %+v", afterRemoveMulti)
	}

	// Deleting a shared Tag removes it from Pages automatically.
	delTagRec := deleteRequest(t, handler, "/api/v1/tags/"+tagRunbook, "", cookie)
	if delTagRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE tag Runbook: %d %s", delTagRec.Code, delTagRec.Body.String())
	}
	getVlanRec := getRequest(t, handler, "/api/v1/wiki/pages/"+vlanGuide.ID, "", cookie)
	if getVlanRec.Code != http.StatusOK {
		t.Fatalf("GET vlanGuide after tag delete: %d %s", getVlanRec.Code, getVlanRec.Body.String())
	}
	var vlanAfterTagDelete taggedPageResp
	_ = json.Unmarshal(getVlanRec.Body.Bytes(), &vlanAfterTagDelete)
	if len(vlanAfterTagDelete.Tags) != 0 {
		t.Fatalf("expected 0 tags on vlanGuide after deleting Runbook tag, got %+v", vlanAfterTagDelete.Tags)
	}

	// Deleting a tagged Page cleans up its tag assignments and removes it from tag-filtered listings.
	delPageRec := deleteRequest(t, handler, "/api/v1/wiki/pages/"+switchCabling.ID, "", cookie)
	if delPageRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE switchCabling: %d %s", delPageRec.Code, delPageRec.Body.String())
	}
	if netAfterDelete := getTree("?tag_id=" + url.QueryEscape(tagNetwork)); len(netAfterDelete) != 0 {
		t.Fatalf("expected empty Network tree after deleting last Network-tagged page, got %+v", netAfterDelete)
	}
	// Storage Notes is still intact and tagged.
	if storageRecent := getRecent("?tag_id=" + url.QueryEscape(tagStorage)); len(storageRecent) != 1 || storageRecent[0].ID != storageNotes.ID {
		t.Fatalf("expected Storage Notes to remain tagged, got %+v", storageRecent)
	}
}
