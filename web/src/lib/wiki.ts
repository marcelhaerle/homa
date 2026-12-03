import type { WikiPageTreeItem } from "@/lib/api/client";

export interface FlattenedWikiPageOption {
  id: string;
  title: string;
  path: string;
  depth: number;
}

export function slugifyWikiTitle(title: string): string {
  return title
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 120)
    .replace(/-+$/g, "");
}

export function flattenWikiTree(
  roots: WikiPageTreeItem[],
  excludeSubtreeOfId?: string,
): FlattenedWikiPageOption[] {
  const out: FlattenedWikiPageOption[] = [];
  const walk = (items: WikiPageTreeItem[], depth: number) => {
    for (const item of items) {
      if (excludeSubtreeOfId && item.id === excludeSubtreeOfId) {
        continue;
      }
      out.push({
        id: item.id,
        title: item.title,
        path: item.path,
        depth,
      });
      if (item.children && item.children.length > 0) {
        walk(item.children, depth + 1);
      }
    }
  };
  walk(roots, 0);
  return out;
}

function findWikiNode(
  roots: WikiPageTreeItem[],
  predicate: (item: WikiPageTreeItem) => boolean,
): WikiPageTreeItem | null {
  for (const item of roots) {
    if (predicate(item)) {
      return item;
    }
    if (item.children && item.children.length > 0) {
      const found = findWikiNode(item.children, predicate);
      if (found) {
        return found;
      }
    }
  }
  return null;
}

export function findWikiNodeByPath(
  roots: WikiPageTreeItem[],
  targetPath: string,
): WikiPageTreeItem | null {
  return findWikiNode(roots, (item) => item.path === targetPath);
}

export function findWikiNodeById(
  roots: WikiPageTreeItem[],
  targetId: string,
): WikiPageTreeItem | null {
  return findWikiNode(roots, (item) => item.id === targetId);
}

export type ParsedWikiRoute =
  | { kind: "landing" }
  | { kind: "new" }
  | { kind: "edit"; pagePath: string }
  | { kind: "view"; pagePath: string };

/**
 * Parses a splat path under `/wiki` into its semantic mode:
 * - "" or "/"               -> landing (`/wiki`)
 * - "-/new"                 -> create (`/wiki/-/new?parent=<id>&slug=<slug>`)
 * - "<path...>/-/edit"      -> edit (`/wiki/<path...>/-/edit`)
 * - "<path...>"             -> view (`/wiki/<path...>`)
 */
export function parseWikiSplat(rawSplat: string | undefined): ParsedWikiRoute {
  const cleaned = (rawSplat ?? "").replace(/^\/+|\/+$/g, "");
  if (!cleaned) {
    return { kind: "landing" };
  }
  if (cleaned === "-/new") {
    return { kind: "new" };
  }
  if (cleaned.endsWith("/-/edit")) {
    const pagePath = cleaned.slice(0, -"/-/edit".length).replace(/^\/+|\/+$/g, "");
    if (pagePath) {
      return { kind: "edit", pagePath };
    }
  }
  return { kind: "view", pagePath: cleaned };
}
