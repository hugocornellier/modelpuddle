The same malformed upload gets 400 from our test client but 200 from the field units on slow links.

Our tide gauges upload readings to the base station as chunked HTTP uploads. One batch of gauges has a firmware fault that writes two stray bytes after the data of a chunk. When we replay a captured upload from our test client, which sends it in one go, the station answers 400 and stores nothing, which is right. When a gauge sends the very same bytes over its cellular link, the station answers 200 and stores the readings.

A small example. Write CR LF for a carriage return followed by a line feed. The body 5, CR LF, hello, XX, 0, CR LF, CR LF gets 400 when it arrives in one read. It gets 200 when the link delivers 5, CR LF, hel in one read and lo, XX, 0, CR LF, CR LF in the next.

What we need:

- In a chunked upload, the data of every chunk must be followed by CR LF. Any other bytes there make the upload malformed, and a malformed upload gets 400.
- The answer must not depend on how the bytes are split into reads. The same bytes must get the same answer, and an accepted upload must store the same body and trailers, whether they arrive in one read, in two or three reads, or one byte at a time, wherever the splits fall.
- Uploads that are accepted today when they arrive in one read must still be accepted, with their chunk extensions and trailers as before.
- The body size limit still applies: an upload over it must get 413 as soon as the station can see it is too big, without waiting for the rest of the upload.
