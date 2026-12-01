import { Workbook, type WorkbookData } from "../engine/workbook";

export interface KeyValueStore {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

const STORAGE_KEY = "budget-sheet:workbook";

function browserStore(): KeyValueStore | null {
  try {
    return typeof localStorage === "undefined" ? null : localStorage;
  } catch {
    return null;
  }
}

/** The saved workbook, or null when nothing usable is saved. */
export function loadWorkbook(store: KeyValueStore | null = browserStore()): Workbook | null {
  if (!store) {
    return null;
  }
  let text: string | null;
  try {
    text = store.getItem(STORAGE_KEY);
  } catch {
    return null;
  }
  if (!text) {
    return null;
  }
  try {
    return Workbook.fromJSON(JSON.parse(text) as WorkbookData);
  } catch {
    return null;
  }
}

export function saveWorkbook(book: Workbook, store: KeyValueStore | null = browserStore()): boolean {
  if (!store) {
    return false;
  }
  try {
    store.setItem(STORAGE_KEY, JSON.stringify(book.toJSON()));
    return true;
  } catch {
    return false;
  }
}

export function downloadName(title: string, extension: string): string {
  const safe = title.trim().replace(/[^A-Za-z0-9 _-]+/g, "").replace(/\s+/g, "-") || "workbook";
  return `${safe.toLowerCase()}.${extension}`;
}
