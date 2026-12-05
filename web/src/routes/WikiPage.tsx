import { Button } from "@/components/ui/button";
import { Modal } from "@/components/ui/modal";
import { TagChip } from "@/components/ui/tag-chip";
import { WikiMarkdownView } from "@/components/wiki/WikiMarkdownView";
import { WikiPageForm, type WikiPageFormValues } from "@/components/wiki/WikiPageForm";
import { WikiSearchView } from "@/components/wiki/WikiSearchView";
import { WikiTreeSidebar } from "@/components/wiki/WikiTreeSidebar";
import {
  WikiEditConflictError,
  type WikiPage as WikiPageData,
  type WikiPageTreeItem,
  createWikiPage,
  deleteWikiPage,
  getWikiPageByPath,
  getWikiTree,
  listRecentWikiPages,
  listTags,
  listWikiPageBacklinks,
  updateWikiPage,
} from "@/lib/api/client";
import { formatUTCTimestamp } from "@/lib/inventory";
import { findWikiNodeByPath, parseNewWikiPageParams, parseWikiSplat } from "@/lib/wiki";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useRouterState } from "@tanstack/react-router";
import { ChevronRight, Clock, FilePlus, Link2, Pencil, Plus, Trash2, User } from "lucide-react";
import { Fragment, useEffect, useState } from "react";

function LandingTreeList({ items, depth = 0 }: { items: WikiPageTreeItem[]; depth?: number }) {
  return (
    <ul className="space-y-1">
      {items.map((item) => (
        <li key={item.id}>
          <div
            className="flex items-center justify-between gap-3 py-1.5 hover:bg-elevated/60"
            style={{ paddingLeft: `${8 + depth * 18}px`, paddingRight: "8px" }}
          >
            <Link
              to={`/wiki/${item.path}`}
              className="min-w-0 flex-1 truncate text-[13px] font-medium text-ink hover:text-accent"
            >
              {item.title}
            </Link>
            <span className="shrink-0 font-mono text-[11px] text-ink-subtle">/{item.path}</span>
          </div>
          {item.children && item.children.length > 0 && (
            <LandingTreeList items={item.children} depth={depth + 1} />
          )}
        </li>
      ))}
    </ul>
  );
}

function WikiLandingView({
  tree,
  treeLoading,
  selectedTagIds,
}: {
  tree: WikiPageTreeItem[];
  treeLoading: boolean;
  selectedTagIds: string[];
}) {
  const recentQuery = useQuery({
    queryKey: ["wiki", "recent", selectedTagIds],
    queryFn: () => listRecentWikiPages(15, selectedTagIds),
  });

  const recentPages = recentQuery.data ?? [];
  const hasTagFilter = selectedTagIds.length > 0;

  return (
    <div className="space-y-8">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-hairline pb-4">
        <div className="space-y-1">
          <h1 className="text-lg font-semibold tracking-tight text-ink">Wiki</h1>
          <p className="text-[13px] text-ink-muted">
            Long-form homelab documentation organized as a navigable page tree.
          </p>
        </div>
        {(tree.length > 0 || hasTagFilter) && (
          <Link to="/wiki/-/new">
            <Button variant="primary" size="sm" className="gap-1.5">
              <Plus size={16} strokeWidth={1.5} />
              New Page
            </Button>
          </Link>
        )}
      </div>

      {!treeLoading && tree.length === 0 && !hasTagFilter ? (
        <section className="max-w-xl space-y-3 bg-surface p-6">
          <h2 className="text-[15px] font-semibold text-ink">No wiki pages yet</h2>
          <p className="text-[13px] leading-relaxed text-ink-muted">
            Start documenting your homelab architecture, runbooks, VLANs, and backup procedures.
          </p>
          <div>
            <Link to="/wiki/-/new">
              <Button variant="primary" size="sm" className="gap-1.5">
                <Plus size={15} strokeWidth={1.5} />
                Create your first page
              </Button>
            </Link>
          </div>
        </section>
      ) : (
        <div className="grid grid-cols-1 gap-8 xl:grid-cols-2">
          <section className="space-y-3">
            <h2 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
              Recently updated
            </h2>
            {recentQuery.isLoading ? (
              <div className="space-y-2">
                <div className="h-11 w-full animate-pulse bg-surface" />
                <div className="h-11 w-full animate-pulse bg-surface" />
              </div>
            ) : recentPages.length === 0 ? (
              <p className="text-[13px] text-ink-subtle">
                {hasTagFilter
                  ? "No recently updated pages match the selected tags."
                  : "No recently updated pages."}
              </p>
            ) : (
              <ul className="divide-y divide-hairline bg-surface">
                {recentPages.map((page) => (
                  <li key={page.id}>
                    <Link
                      to={`/wiki/${page.path}`}
                      className="flex items-center justify-between gap-4 px-4 py-3 transition-colors duration-100 hover:bg-elevated"
                    >
                      <div className="min-w-0 space-y-1">
                        <div className="truncate text-[13px] font-medium text-ink">
                          {page.title}
                        </div>
                        <div className="truncate font-mono text-[11px] text-ink-subtle">
                          /{page.path}
                        </div>
                        {page.tags && page.tags.length > 0 && (
                          <div className="flex flex-wrap gap-1 pt-0.5">
                            {page.tags.map((tag) => (
                              <TagChip key={tag.id} tag={tag} />
                            ))}
                          </div>
                        )}
                      </div>
                      <div className="shrink-0 text-right text-[11px] text-ink-subtle tabular-nums">
                        <div>{formatUTCTimestamp(page.updated_at)}</div>
                        {page.last_edited_by && (
                          <div>{page.last_edited_by.display_name || page.last_edited_by.email}</div>
                        )}
                      </div>
                    </Link>
                  </li>
                ))}
              </ul>
            )}
          </section>

          <section className="space-y-3">
            <h2 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
              Page Tree
            </h2>
            {treeLoading ? (
              <div className="space-y-2">
                <div className="h-9 w-full animate-pulse bg-surface" />
                <div className="h-9 w-4/5 animate-pulse bg-surface" />
              </div>
            ) : tree.length === 0 && hasTagFilter ? (
              <p className="text-[13px] text-ink-subtle">No pages match the selected tags.</p>
            ) : (
              <div className="bg-surface p-2">
                <LandingTreeList items={tree} />
              </div>
            )}
          </section>
        </div>
      )}
    </div>
  );
}

function WikiPageNotFound({
  pagePath,
  tree,
}: {
  pagePath: string;
  tree: WikiPageTreeItem[];
}) {
  const navigate = useNavigate();

  const handleCreateThisPage = () => {
    const segments = pagePath.split("/").filter(Boolean);
    const slug = segments[segments.length - 1] ?? "";
    const parentPath = segments.slice(0, -1).join("/");
    const parentNode = parentPath ? findWikiNodeByPath(tree, parentPath) : null;

    const params = new URLSearchParams();
    if (parentNode) {
      params.set("parent", parentNode.id);
    }
    if (slug && slug !== "-") {
      params.set("slug", slug);
    }
    const qs = params.toString();
    void navigate({ to: qs ? `/wiki/-/new?${qs}` : "/wiki/-/new" });
  };

  return (
    <section className="max-w-xl space-y-4 bg-surface p-6">
      <div className="space-y-1">
        <h1 className="text-lg font-semibold tracking-tight text-ink">Page not found</h1>
        <p className="font-mono text-[12px] text-ink-subtle">/wiki/{pagePath}</p>
      </div>
      <p className="text-[13px] leading-relaxed text-ink-muted">
        No Wiki Page exists at this path yet. You can create it now or pick another page from the
        tree.
      </p>
      <div className="flex items-center gap-2">
        <Button variant="primary" size="sm" onClick={handleCreateThisPage} className="gap-1.5">
          <FilePlus size={15} strokeWidth={1.5} />
          Create this page
        </Button>
        <Link to="/wiki">
          <Button variant="secondary" size="sm">
            Back to Wiki
          </Button>
        </Link>
      </div>
    </section>
  );
}

function WikiPageBacklinks({ pageId }: { pageId: string }) {
  const backlinksQuery = useQuery({
    queryKey: ["wiki", "page", "backlinks", pageId],
    queryFn: () => listWikiPageBacklinks(pageId),
  });
  const backlinks = backlinksQuery.data ?? [];

  return (
    <section aria-labelledby="wiki-backlinks-heading" className="max-w-3xl space-y-3 pt-4">
      <div className="flex items-center gap-2">
        <Link2 size={14} strokeWidth={1.5} className="text-ink-subtle" aria-hidden="true" />
        <h2
          id="wiki-backlinks-heading"
          className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle"
        >
          Backlinks{backlinks.length > 0 ? ` (${backlinks.length})` : ""}
        </h2>
      </div>

      {backlinksQuery.isLoading ? (
        <div className="space-y-2">
          <div className="h-9 w-full animate-pulse bg-surface" />
        </div>
      ) : backlinks.length === 0 ? (
        <p className="text-[13px] text-ink-subtle">No pages mention this page yet.</p>
      ) : (
        <ul className="divide-y divide-hairline bg-surface">
          {backlinks.map((bl) => (
            <li key={bl.id}>
              <Link
                to={`/wiki/${bl.path}`}
                className="flex items-center justify-between gap-4 px-3.5 py-2.5 transition-colors duration-100 hover:bg-elevated"
              >
                <span className="truncate text-[13px] font-medium text-ink">{bl.title}</span>
                <span className="shrink-0 font-mono text-[11px] text-ink-subtle">/{bl.path}</span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function WikiPageView({
  page,
  onRequestDelete,
}: {
  page: WikiPageData;
  onRequestDelete: () => void;
}) {
  const crumbs = page.breadcrumbs ?? [];
  const editorLabel =
    page.last_edited_by?.display_name || page.last_edited_by?.email || "Unknown user";

  return (
    <article className="space-y-6">
      <nav aria-label="Breadcrumb" className="flex flex-wrap items-center gap-1.5 text-[12px]">
        <Link to="/wiki" className="text-ink-subtle hover:text-ink">
          Wiki
        </Link>
        {crumbs.map((crumb, index) => {
          const isLast = index === crumbs.length - 1;
          return (
            <Fragment key={crumb.id}>
              <ChevronRight size={13} strokeWidth={1.5} className="text-ink-subtle" />
              {isLast ? (
                <span aria-current="page" className="font-medium text-ink">
                  {crumb.title}
                </span>
              ) : (
                <Link to={`/wiki/${crumb.path}`} className="text-ink-subtle hover:text-ink">
                  {crumb.title}
                </Link>
              )}
            </Fragment>
          );
        })}
      </nav>

      <header className="space-y-3 border-b border-hairline pb-4">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <h1 className="text-xl font-semibold tracking-tight text-ink">{page.title}</h1>
            <div className="font-mono text-[12px] text-ink-subtle">/wiki/{page.path}</div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Link to={`/wiki/${page.path}/-/edit`}>
              <Button variant="primary" size="sm" className="gap-1.5">
                <Pencil size={14} strokeWidth={1.5} />
                Edit
              </Button>
            </Link>
            <Link to={`/wiki/-/new?parent=${encodeURIComponent(page.id)}`}>
              <Button variant="secondary" size="sm" className="gap-1.5">
                <Plus size={14} strokeWidth={1.5} />
                Add Child
              </Button>
            </Link>
            <Button
              variant="ghost"
              size="sm"
              onClick={onRequestDelete}
              className="gap-1.5 text-ink-muted hover:text-status-err"
            >
              <Trash2 size={14} strokeWidth={1.5} />
              Delete
            </Button>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-x-5 gap-y-1 text-[12px] text-ink-subtle tabular-nums">
          <span className="inline-flex items-center gap-1.5">
            <Clock size={13} strokeWidth={1.5} />
            Created {formatUTCTimestamp(page.created_at)}
          </span>
          <span>Updated {formatUTCTimestamp(page.updated_at)}</span>
          <span className="inline-flex items-center gap-1.5">
            <User size={13} strokeWidth={1.5} />
            Last edited by {editorLabel}
          </span>
        </div>

        {page.tags && page.tags.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5">
            {page.tags.map((tag) => (
              <TagChip key={tag.id} tag={tag} />
            ))}
          </div>
        )}
      </header>

      {page.body.trim() ? (
        <WikiMarkdownView content={page.body} mentions={page.mentions ?? []} />
      ) : (
        <p className="text-[13px] italic text-ink-subtle">
          This page has no content yet. Click Edit to start writing.
        </p>
      )}

      <WikiPageBacklinks pageId={page.id} />
    </article>
  );
}

export function WikiPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const location = useRouterState({ select: (state) => state.location });

  const rawSplat = location.pathname.replace(/^\/wiki\/?/, "");
  const route = parseWikiSplat(rawSplat);

  const newPageParams = parseNewWikiPageParams(location.searchStr);
  const initialSearchQuery =
    route.kind === "search" ? (new URLSearchParams(location.searchStr ?? "").get("q") ?? "") : "";

  const [selectedTagIds, setSelectedTagIds] = useState<string[]>([]);
  const [deleteModalOpen, setDeleteModalOpen] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const [formErrorState, setFormErrorState] = useState<{ path: string; message: string } | null>(
    null,
  );
  const [editConflictState, setEditConflictState] = useState<{
    path: string;
    currentPage: WikiPageData;
  } | null>(null);
  const formError =
    formErrorState && formErrorState.path === location.pathname ? formErrorState.message : null;
  const editConflict =
    editConflictState && editConflictState.path === location.pathname
      ? editConflictState.currentPage
      : null;
  const setFormError = (message: string | null) => {
    setFormErrorState(message ? { path: location.pathname, message } : null);
  };

  const tagsQuery = useQuery({
    queryKey: ["inventory", "tags"],
    queryFn: listTags,
  });
  const availableTags = tagsQuery.data ?? [];

  const treeQuery = useQuery({
    queryKey: ["wiki", "tree", selectedTagIds],
    queryFn: () => getWikiTree(selectedTagIds),
  });
  const tree = treeQuery.data ?? [];

  const unfilteredTreeQuery = useQuery({
    queryKey: ["wiki", "tree", []],
    queryFn: () => getWikiTree(),
    enabled: selectedTagIds.length > 0 && (route.kind === "new" || route.kind === "edit"),
  });
  const formTree = selectedTagIds.length > 0 ? (unfilteredTreeQuery.data ?? tree) : tree;

  const toggleTagFilter = (tagId: string) => {
    setSelectedTagIds((prev) =>
      prev.includes(tagId) ? prev.filter((id) => id !== tagId) : [...prev, tagId],
    );
  };

  const activePagePath = route.kind === "view" || route.kind === "edit" ? route.pagePath : "";

  const pageQuery = useQuery({
    queryKey: ["wiki", "page", "by-path", activePagePath],
    queryFn: () => getWikiPageByPath(activePagePath),
    enabled: Boolean(activePagePath),
    refetchOnWindowFocus: route.kind !== "edit",
  });

  const createMutation = useMutation({
    mutationFn: (values: WikiPageFormValues) =>
      createWikiPage({
        title: values.title,
        slug: values.slug || undefined,
        body: values.body,
        parent_page_id: values.parentPageId || undefined,
        tag_ids: values.tagIds,
      }),
    onSuccess: async (created) => {
      setFormError(null);
      await queryClient.invalidateQueries({ queryKey: ["wiki"] });
      await navigate({ to: `/wiki/${created.path}`, ignoreBlocker: true });
    },
    onError: (err) => {
      setFormError(err instanceof Error ? err.message : "Failed to create page");
    },
  });

  const updateMutation = useMutation({
    mutationFn: ({
      id,
      values,
      expectedUpdatedAt,
    }: {
      id: string;
      values: WikiPageFormValues;
      expectedUpdatedAt?: string;
    }) =>
      updateWikiPage(id, {
        title: values.title,
        slug: values.slug,
        body: values.body,
        parent_page_id: values.parentPageId,
        tag_ids: values.tagIds,
        expected_updated_at: expectedUpdatedAt,
      }),
    onSuccess: async (updated) => {
      setFormError(null);
      setEditConflictState(null);
      await queryClient.invalidateQueries({ queryKey: ["wiki"] });
      await navigate({ to: `/wiki/${updated.path}`, ignoreBlocker: true });
    },
    onError: (err) => {
      if (err instanceof WikiEditConflictError) {
        setFormError(null);
        setEditConflictState({ path: location.pathname, currentPage: err.currentPage });
        return;
      }
      setEditConflictState(null);
      setFormError(err instanceof Error ? err.message : "Failed to save changes");
    },
  });

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteWikiPage(id),
    onSuccess: async () => {
      const currentPage = pageQuery.data;
      const crumbs = currentPage?.breadcrumbs ?? [];
      const parentPath = crumbs.length >= 2 ? crumbs[crumbs.length - 2]?.path : "";
      setDeleteModalOpen(false);
      setDeleteError(null);
      await queryClient.invalidateQueries({ queryKey: ["wiki"] });
      await navigate({ to: parentPath ? `/wiki/${parentPath}` : "/wiki" });
    },
    onError: (err) => {
      setDeleteError(err instanceof Error ? err.message : "Failed to delete page");
    },
  });

  const currentPage = pageQuery.data;
  const childCount = currentPage?.child_count ?? 0;

  useEffect(() => {
    if (!currentPage || !activePagePath || currentPage.path === activePagePath) {
      return;
    }
    queryClient.setQueryData(["wiki", "page", "by-path", currentPage.path], currentPage);
    const targetUrl =
      route.kind === "edit" ? `/wiki/${currentPage.path}/-/edit` : `/wiki/${currentPage.path}`;
    void navigate({ to: targetUrl, replace: true, ignoreBlocker: true });
  }, [activePagePath, currentPage, navigate, queryClient, route.kind]);

  return (
    <div className="flex flex-col gap-6 lg:flex-row lg:items-start">
      <WikiTreeSidebar
        roots={tree}
        isLoading={treeQuery.isLoading}
        activePath={currentPage?.path ?? (activePagePath || undefined)}
        isSearchActive={route.kind === "search"}
        availableTags={availableTags}
        selectedTagIds={selectedTagIds}
        onToggleTag={toggleTagFilter}
        onClearTags={() => setSelectedTagIds([])}
      />

      <div className="min-w-0 flex-1">
        {route.kind === "landing" && (
          <WikiLandingView
            tree={tree}
            treeLoading={treeQuery.isLoading}
            selectedTagIds={selectedTagIds}
          />
        )}

        {route.kind === "search" && (
          <WikiSearchView key={initialSearchQuery} initialQuery={initialSearchQuery} />
        )}

        {route.kind === "new" && (
          <WikiPageForm
            key={newPageParams.key}
            mode="create"
            initialValues={{
              title: newPageParams.title,
              slug: newPageParams.slug,
              body: newPageParams.body,
              parentPageId: newPageParams.parentPageId,
              tagIds: [],
            }}
            initialMentions={newPageParams.initialMentions}
            availableTags={availableTags}
            tree={formTree}
            submitting={createMutation.isPending}
            errorMessage={formError}
            onSubmit={(values) => {
              setFormError(null);
              createMutation.mutate(values);
            }}
            onCancel={() => {
              setFormError(null);
              void navigate({ to: "/wiki" });
            }}
          />
        )}

        {route.kind === "view" &&
          (pageQuery.isLoading ? (
            <div className="space-y-4">
              <div className="h-5 w-48 animate-pulse bg-surface" />
              <div className="h-8 w-80 animate-pulse bg-surface" />
              <div className="h-48 w-full max-w-3xl animate-pulse bg-surface" />
            </div>
          ) : pageQuery.isError ? (
            <div
              role="alert"
              className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-status-err"
            >
              {pageQuery.error instanceof Error
                ? pageQuery.error.message
                : "Failed to load wiki page."}
            </div>
          ) : !currentPage ? (
            <WikiPageNotFound pagePath={route.pagePath} tree={tree} />
          ) : (
            <WikiPageView
              page={currentPage}
              onRequestDelete={() => {
                setDeleteError(null);
                setDeleteModalOpen(true);
              }}
            />
          ))}

        {route.kind === "edit" &&
          (pageQuery.isLoading ? (
            <div className="space-y-4">
              <div className="h-8 w-64 animate-pulse bg-surface" />
              <div className="h-64 w-full max-w-3xl animate-pulse bg-surface" />
            </div>
          ) : pageQuery.isError ? (
            <div
              role="alert"
              className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-status-err"
            >
              {pageQuery.error instanceof Error
                ? pageQuery.error.message
                : "Failed to load wiki page."}
            </div>
          ) : !currentPage ? (
            <WikiPageNotFound pagePath={route.pagePath} tree={tree} />
          ) : (
            <WikiPageForm
              key={`edit:${currentPage.id}:${currentPage.updated_at}`}
              mode="edit"
              initialValues={{
                title: currentPage.title,
                slug: currentPage.slug,
                body: currentPage.body,
                parentPageId: currentPage.parent_page_id ?? "",
                tagIds: (currentPage.tags ?? []).map((t) => t.id),
              }}
              initialMentions={currentPage.mentions ?? []}
              availableTags={availableTags}
              tree={formTree}
              editingPageId={currentPage.id}
              submitting={updateMutation.isPending}
              errorMessage={formError}
              conflict={
                editConflict
                  ? {
                      page: editConflict,
                      onReload: () => {
                        setFormError(null);
                        setEditConflictState(null);
                        queryClient.setQueryData(
                          ["wiki", "page", "by-path", activePagePath],
                          editConflict,
                        );
                        queryClient.setQueryData(
                          ["wiki", "page", "by-path", editConflict.path],
                          editConflict,
                        );
                        void queryClient.invalidateQueries({ queryKey: ["wiki", "tree"] });
                        void queryClient.invalidateQueries({ queryKey: ["wiki", "recent"] });
                      },
                      onOverwrite: (values) => {
                        setFormError(null);
                        updateMutation.mutate({ id: currentPage.id, values });
                      },
                    }
                  : null
              }
              onSubmit={(values) => {
                setFormError(null);
                updateMutation.mutate({
                  id: currentPage.id,
                  values,
                  expectedUpdatedAt: currentPage.updated_at,
                });
              }}
              onCancel={() => {
                setFormError(null);
                setEditConflictState(null);
                void navigate({ to: `/wiki/${currentPage.path}` });
              }}
            />
          ))}
      </div>

      <Modal
        open={deleteModalOpen && Boolean(currentPage)}
        title={currentPage ? `Delete "${currentPage.title}"?` : "Delete page?"}
        description="This action permanently deletes the page and cannot be undone."
        onClose={() => {
          setDeleteModalOpen(false);
          setDeleteError(null);
        }}
      >
        <div className="space-y-4">
          <p className="text-[13px] text-ink">
            {childCount} child {childCount === 1 ? "page" : "pages"} will move up
            {currentPage?.parent_page_id ? " to the parent page." : " to the root level."}
          </p>

          {deleteError && (
            <div
              role="alert"
              className="border-l-2 border-status-err bg-surface px-3 py-2 text-[13px] text-status-err"
            >
              {deleteError}
            </div>
          )}

          <div className="flex items-center justify-end gap-2 pt-2">
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() => {
                setDeleteModalOpen(false);
                setDeleteError(null);
              }}
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              size="sm"
              disabled={deleteMutation.isPending}
              onClick={() => {
                if (currentPage) {
                  deleteMutation.mutate(currentPage.id);
                }
              }}
            >
              {deleteMutation.isPending ? "Deleting..." : "Delete Page"}
            </Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
