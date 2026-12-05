import type { WikiPageTreeItem, WikiResolvedMention } from "@/lib/api/client";
import {
  type MentionEntityType,
  formatWikiMention,
  sanitizeMentionLabel,
} from "@/lib/wiki-mentions";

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
  | { kind: "search" }
  | { kind: "edit"; pagePath: string }
  | { kind: "view"; pagePath: string };

/**
 * Parses a splat path under `/wiki` into its semantic mode:
 * - "" or "/"               -> landing (`/wiki`)
 * - "-/new"                 -> create (`/wiki/-/new?parent=<id>&slug=<slug>`)
 * - "-/search"              -> search (`/wiki/-/search?q=<query>`)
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
  if (cleaned === "-/search") {
    return { kind: "search" };
  }
  if (cleaned.endsWith("/-/edit")) {
    const pagePath = cleaned.slice(0, -"/-/edit".length).replace(/^\/+|\/+$/g, "");
    if (pagePath) {
      return { kind: "edit", pagePath };
    }
  }
  return { kind: "view", pagePath: cleaned };
}

export function buildNewWikiPageUrl(options: {
  mentionType: MentionEntityType;
  mentionId: string;
  mentionLabel: string;
  title?: string;
}): string {
  const params = new URLSearchParams();
  params.set("mention_type", options.mentionType);
  params.set("mention_id", options.mentionId);
  params.set("mention_label", options.mentionLabel);
  if (options.title) {
    params.set("title", options.title);
  }
  return `/wiki/-/new?${params.toString()}`;
}

export interface ParsedNewWikiPageParams {
  key: string;
  parentPageId: string;
  slug: string;
  title: string;
  body: string;
  initialMentions: WikiResolvedMention[];
}

export function parseNewWikiPageParams(searchStr: string | undefined): ParsedNewWikiPageParams {
  const searchParams = new URLSearchParams(searchStr ?? "");
  const parentPageId = searchParams.get("parent") ?? "";
  const slug = searchParams.get("slug") ?? "";
  const titleParam = searchParams.get("title") ?? "";
  const mentionType = searchParams.get("mention_type") ?? "";
  const mentionId = searchParams.get("mention_id") ?? "";
  const mentionLabel = searchParams.get("mention_label") ?? "";
  const hasMention = Boolean(mentionType && mentionId && mentionLabel);

  return {
    key: `new:${parentPageId}:${slug}:${titleParam}:${mentionType}:${mentionId}`,
    parentPageId,
    slug,
    title: titleParam || (hasMention ? mentionLabel : ""),
    body: hasMention ? `${formatWikiMention(mentionType, mentionId, mentionLabel)}\n\n` : "",
    initialMentions: hasMention
      ? [
          {
            type: mentionType,
            id: mentionId,
            label: sanitizeMentionLabel(mentionLabel),
            deleted: false,
          },
        ]
      : [],
  };
}
