const WIKI_MENTION_SOURCE = String.raw`\[\[([a-z][a-z0-9_]*):([^\[\]|\s]+)\|([^\[\]\r\n]+)\]\]`;

export interface MentionTrigger {
  trigger: "[[" | "@";
  from: number;
  to: number;
  query: string;
}

const MENTION_TYPE_LABELS = {
  node: "Node",
  subnet: "Subnet",
  ip: "IP",
  service: "Service",
  dns_zone: "DNS Zone",
  dns_record: "DNS Record",
  proxy_route: "Proxy Route",
  automation_target: "Target",
  check: "Check",
  page: "Page",
} as const;

export type MentionType = keyof typeof MENTION_TYPE_LABELS;
export type MentionEntityType = Exclude<MentionType, "page">;

export function mentionTypeLabel(type: string): string {
  return (MENTION_TYPE_LABELS as Record<string, string>)[type] ?? type.replace(/_/g, " ");
}

export function mentionKey(type: string, id: string): string {
  return `${type}:${id}`;
}

export function sanitizeMentionLabel(label: string): string {
  const cleaned = label.replace(/[\[\]\r\n]+/g, " ").trim();
  return cleaned || "untitled";
}

export function formatWikiMention(type: string, id: string, label: string): string {
  return `[[${type}:${id}|${sanitizeMentionLabel(label)}]]`;
}

/**
 * Detects an active `[[` or `@` mention autocomplete trigger immediately before `cursorPos`.
 * `@` only triggers at the start of a line or after whitespace so email addresses do not trigger.
 */
export function detectMentionTrigger(doc: string, cursorPos: number): MentionTrigger | null {
  if (cursorPos < 0 || cursorPos > doc.length) {
    return null;
  }
  const lineStart = doc.lastIndexOf("\n", cursorPos - 1) + 1;
  const linePrefix = doc.slice(lineStart, cursorPos);

  const bracketIdx = linePrefix.lastIndexOf("[[");
  if (bracketIdx !== -1) {
    const after = linePrefix.slice(bracketIdx + 2);
    if (!after.includes("[") && !after.includes("]")) {
      return {
        trigger: "[[",
        from: lineStart + bracketIdx,
        to: cursorPos,
        query: after,
      };
    }
  }

  const atMatch = /(?:^|\s)@([^\s\[\]]*)$/.exec(linePrefix);
  if (atMatch) {
    const query = atMatch[1] ?? "";
    const atIndex = linePrefix.length - query.length - 1;
    return {
      trigger: "@",
      from: lineStart + atIndex,
      to: cursorPos,
      query,
    };
  }

  return null;
}

interface MdastNode {
  type: string;
  value?: string;
  children?: MdastNode[];
  data?: {
    hName?: string;
    hProperties?: Record<string, string>;
  };
}

function splitTextIntoMentions(value: string): MdastNode[] | null {
  const regex = new RegExp(WIKI_MENTION_SOURCE, "g");
  let match = regex.exec(value);
  if (!match) {
    return null;
  }

  const nodes: MdastNode[] = [];
  let lastIndex = 0;

  while (match !== null) {
    const [fullMatch, targetType, targetId, label] = match;
    const start = match.index;
    if (start > lastIndex) {
      nodes.push({ type: "text", value: value.slice(lastIndex, start) });
    }
    nodes.push({
      type: "wikiMention",
      data: {
        hName: "span",
        hProperties: {
          "data-wiki-mention": "true",
          "data-mention-type": targetType,
          "data-mention-id": targetId,
          "data-mention-label": label,
        },
      },
    });
    lastIndex = start + fullMatch.length;
    match = regex.exec(value);
  }

  if (lastIndex < value.length) {
    nodes.push({ type: "text", value: value.slice(lastIndex) });
  }
  return nodes;
}

function transformNode(node: MdastNode): void {
  if (node.type === "code" || node.type === "inlineCode" || !Array.isArray(node.children)) {
    return;
  }

  const nextChildren: MdastNode[] = [];
  let changed = false;

  for (const child of node.children) {
    if (child.type === "text" && typeof child.value === "string") {
      const split = splitTextIntoMentions(child.value);
      if (split) {
        nextChildren.push(...split);
        changed = true;
        continue;
      }
    } else {
      transformNode(child);
    }
    nextChildren.push(child);
  }

  if (changed) {
    node.children = nextChildren;
  }
}

/**
 * Remark plugin that converts stored Mention tokens `[[<type>:<id>|<label>]]`
 * in text nodes (excluding code blocks and inline code) into `<span data-wiki-mention="true">`
 * hast elements rendered as chips by `WikiMarkdownView`.
 */
export function remarkWikiMentions() {
  return (tree: MdastNode) => {
    transformNode(tree);
  };
}
