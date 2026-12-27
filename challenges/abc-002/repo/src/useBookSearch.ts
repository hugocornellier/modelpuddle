import { useEffect, useState } from "react";

import { searchBooks, type Book } from "./api";

export function useBookSearch(query: string) {
  const [books, setBooks] = useState<Book[]>([]);
  const [isLoading, setIsLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const search = query.trim();
    if (!search) {
      setBooks([]);
      setIsLoading(false);
      setError(null);
      return;
    }

    setIsLoading(true);
    setError(null);
    window.setTimeout(() => {
      searchBooks(search)
        .then(setBooks)
        .catch(() => setError("Search unavailable."))
        .finally(() => setIsLoading(false));
    }, 250);
  }, [query]);

  return { books, isLoading, error };
}
