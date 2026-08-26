"use client";

// A code block with a copy-to-clipboard button — every snippet on the
// docs page uses this so commands and configs are one click away.
import { useState } from "react";

export function CodeBlock({
  code,
  label,
}: {
  code: string;
  label?: string;
}) {
  const [copied, setCopied] = useState(false);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(code);
      setCopied(true);
      setTimeout(() => setCopied(false), 1600);
    } catch {
      // clipboard unavailable (permissions) — nothing to do
    }
  };

  return (
    <div className="code-wrap">
      <button
        className="btn btn-ghost btn-sm code-copy"
        onClick={copy}
        aria-label={`Copy ${label ?? "code"}`}
      >
        {copied ? "copied ✓" : "copy"}
      </button>
      <pre className="code-block">{code}</pre>
    </div>
  );
}
