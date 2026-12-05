import { type MarkdownFormatAction, computeMarkdownFormatChange } from "@/lib/markdown-formatting";
import { describe, expect, it } from "vitest";

function apply(doc: string, from: number, to: number, action: MarkdownFormatAction) {
  const change = computeMarkdownFormatChange(doc, from, to, action);
  const nextDoc = doc.slice(0, change.from) + change.insert + doc.slice(change.to);
  return {
    doc: nextDoc,
    selected: nextDoc.slice(change.selectionFrom, change.selectionTo),
    selectionFrom: change.selectionFrom,
    selectionTo: change.selectionTo,
  };
}

describe("computeMarkdownFormatChange", () => {
  it("wraps selected text and inserts placeholders when empty for inline formats", () => {
    expect(apply("hello world", 6, 11, "bold")).toMatchObject({
      doc: "hello **world**",
      selected: "world",
    });

    expect(apply("", 0, 0, "bold")).toMatchObject({
      doc: "**bold text**",
      selected: "bold text",
    });

    expect(apply("hello world", 6, 11, "italic")).toMatchObject({
      doc: "hello *world*",
      selected: "world",
    });

    expect(apply("run ping", 4, 8, "inline-code")).toMatchObject({
      doc: "run `ping`",
      selected: "ping",
    });
  });

  it("wraps links around selection and selects url, or inserts placeholder link when empty", () => {
    expect(apply("see Homa docs", 4, 8, "link")).toMatchObject({
      doc: "see [Homa](url) docs",
      selected: "url",
    });

    expect(apply("", 0, 0, "link")).toMatchObject({
      doc: "[link text](url)",
      selected: "link text",
    });
  });

  it("prefixes lines for headings, bullet lists, numbered lists, and task lists", () => {
    expect(apply("Network", 0, 7, "heading")).toMatchObject({
      doc: "## Network",
    });

    expect(apply("one\ntwo", 0, 7, "bullet-list")).toMatchObject({
      doc: "- one\n- two",
    });

    expect(apply("one\ntwo", 0, 7, "numbered-list")).toMatchObject({
      doc: "1. one\n2. two",
    });

    expect(apply("one\ntwo", 0, 7, "task-list")).toMatchObject({
      doc: "- [ ] one\n- [ ] two",
    });

    // Guard against leading newline at position 0 producing an inverted range.
    expect(apply("\nsecond", 0, 0, "heading")).toMatchObject({
      doc: "## Heading\nsecond",
      selected: "Heading",
    });
  });

  it("inserts fenced code blocks and tables cleanly", () => {
    expect(apply("echo hi", 0, 7, "code-block")).toMatchObject({
      doc: "```\necho hi\n```",
      selected: "echo hi",
    });

    const tableResult = apply("Intro", 5, 5, "table");
    expect(tableResult.doc).toBe(
      "Intro\n\n| Column 1 | Column 2 |\n| --- | --- |\n| Cell 1 | Cell 2 |\n",
    );
    expect(tableResult.selected).toBe("Column 1");
  });
});
