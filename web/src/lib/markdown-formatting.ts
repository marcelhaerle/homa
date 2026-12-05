export type MarkdownFormatAction =
  | "heading"
  | "bold"
  | "italic"
  | "bullet-list"
  | "numbered-list"
  | "task-list"
  | "link"
  | "inline-code"
  | "code-block"
  | "table";

export interface MarkdownFormatChange {
  from: number;
  to: number;
  insert: string;
  selectionFrom: number;
  selectionTo: number;
}

function wrapInline(
  doc: string,
  from: number,
  to: number,
  marker: string,
  placeholder: string,
): MarkdownFormatChange {
  const selected = doc.slice(from, to);
  const content = selected.length > 0 ? selected : placeholder;
  const insert = `${marker}${content}${marker}`;
  const selectionFrom = from + marker.length;
  return {
    from,
    to,
    insert,
    selectionFrom,
    selectionTo: selectionFrom + content.length,
  };
}

function prefixLines(
  doc: string,
  from: number,
  to: number,
  getPrefix: (lineIndex: number) => string,
  placeholder: string,
): MarkdownFormatChange {
  const lineStart = from === 0 ? 0 : doc.lastIndexOf("\n", from - 1) + 1;
  const lineEndIndex = doc.indexOf("\n", to);
  const lineEnd = lineEndIndex === -1 ? doc.length : lineEndIndex;
  const block = doc.slice(lineStart, lineEnd);

  if (block.length === 0) {
    const prefix = getPrefix(0);
    const insert = `${prefix}${placeholder}`;
    const selectionFrom = lineStart + prefix.length;
    return {
      from: lineStart,
      to: lineEnd,
      insert,
      selectionFrom,
      selectionTo: selectionFrom + placeholder.length,
    };
  }

  const lines = block.split("\n");
  const prefixed = lines.map((line, index) => `${getPrefix(index)}${line}`).join("\n");
  const firstPrefixLen = getPrefix(0).length;

  return {
    from: lineStart,
    to: lineEnd,
    insert: prefixed,
    selectionFrom: from + firstPrefixLen,
    selectionTo: lineStart + prefixed.length,
  };
}

export function computeMarkdownFormatChange(
  doc: string,
  from: number,
  to: number,
  action: MarkdownFormatAction,
): MarkdownFormatChange {
  switch (action) {
    case "bold":
      return wrapInline(doc, from, to, "**", "bold text");

    case "italic":
      return wrapInline(doc, from, to, "*", "italic text");

    case "inline-code":
      return wrapInline(doc, from, to, "`", "code");

    case "heading":
      return prefixLines(doc, from, to, () => "## ", "Heading");

    case "bullet-list":
      return prefixLines(doc, from, to, () => "- ", "List item");

    case "numbered-list":
      return prefixLines(doc, from, to, (index) => `${index + 1}. `, "List item");

    case "task-list":
      return prefixLines(doc, from, to, () => "- [ ] ", "Task item");

    case "link": {
      const selected = doc.slice(from, to);
      if (selected.length > 0) {
        const insert = `[${selected}](url)`;
        const urlStart = from + selected.length + 3;
        return {
          from,
          to,
          insert,
          selectionFrom: urlStart,
          selectionTo: urlStart + 3,
        };
      }
      const insert = "[link text](url)";
      return {
        from,
        to,
        insert,
        selectionFrom: from + 1,
        selectionTo: from + 10,
      };
    }

    case "code-block": {
      const selected = doc.slice(from, to);
      const content = selected.length > 0 ? selected : "code";
      const needsLeadingNewline = from > 0 && doc[from - 1] !== "\n";
      const needsTrailingNewline = to < doc.length && doc[to] !== "\n";
      const lead = needsLeadingNewline ? "\n" : "";
      const trail = needsTrailingNewline ? "\n" : "";
      const insert = `${lead}\`\`\`\n${content}\n\`\`\`${trail}`;
      const contentStart = from + lead.length + 4;
      return {
        from,
        to,
        insert,
        selectionFrom: contentStart,
        selectionTo: contentStart + content.length,
      };
    }

    case "table": {
      const tableSnippet = "| Column 1 | Column 2 |\n| --- | --- |\n| Cell 1 | Cell 2 |\n";
      let lead = "";
      if (from > 0) {
        if (doc[from - 1] !== "\n") {
          lead = "\n\n";
        } else if (from > 1 && doc[from - 2] !== "\n") {
          lead = "\n";
        }
      }
      const insert = `${lead}${tableSnippet}`;
      const colStart = from + lead.length + 2;
      return {
        from,
        to,
        insert,
        selectionFrom: colStart,
        selectionTo: colStart + "Column 1".length,
      };
    }
  }
}
