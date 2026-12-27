const KEY = "cut-planner.job";

/** The job text saved by the last session, or null. */
export function loadJobText(): string | null {
  try {
    return window.localStorage.getItem(KEY);
  } catch {
    return null;
  }
}

export function saveJobText(text: string): void {
  try {
    window.localStorage.setItem(KEY, text);
  } catch {
    // Private windows may refuse storage; the job still works for this session.
  }
}

/** A file name made from a plate name: lower case, words joined by dashes. */
export function fileNameFor(name: string, extension: string): string {
  const base = name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  return `${base || "plate"}.${extension}`;
}

export function download(fileName: string, text: string, type: string): void {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const link = document.createElement("a");
  link.href = url;
  link.download = fileName;
  link.click();
  URL.revokeObjectURL(url);
}
