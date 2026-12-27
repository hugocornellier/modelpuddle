import { useState } from "react";

import { useBookSearch } from "./useBookSearch";

export function SearchPage() {
  const [query, setQuery] = useState("");
  const { books, isLoading, error } = useBookSearch(query);

  return (
    <main>
      <h1>Book search</h1>
      <label htmlFor="book-query">Search books</label>
      <input
        id="book-query"
        value={query}
        onChange={(event) => setQuery(event.target.value)}
      />
      {isLoading && <p role="status">Searching...</p>}
      {error && <p role="alert">{error}</p>}
      {!query.trim() && <p>Enter a search to see books.</p>}
      {books.length > 0 && (
        <ul>{books.map((book) => <li key={book.id}>{book.title}</li>)}</ul>
      )}
    </main>
  );
}
