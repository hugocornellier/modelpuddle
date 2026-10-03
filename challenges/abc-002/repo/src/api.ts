export interface Book {
  id: string;
  title: string;
}

export async function searchBooks(query: string, signal?: AbortSignal): Promise<Book[]> {
  const response = await fetch(`/api/books?q=${encodeURIComponent(query)}`, { signal });
  if (!response.ok) {
    throw new Error(`Search failed with status ${response.status}`);
  }
  return (await response.json()) as Book[];
}
