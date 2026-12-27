# ruby-001 hidden test trace

Every hidden test in `secret/tests/grade/test_reads.rb`, each check in it,
and the ticket sentence (`description.md`) it enforces. Nothing is checked
that the ticket does not state. The grade suite also runs a copy of the public
file (`test_moorline.rb`, 8 tests), listed at the end.

Ticket sentences, numbered:

- S1 "When we replay a captured upload from our test client, which sends it in one go, the station answers 400 and stores nothing, which is right."
- S2 "When a gauge sends the very same bytes over its cellular link, the station answers 200 and stores the readings."
- S3 "The body 5, CR LF, hello, XX, 0, CR LF, CR LF gets 400 when it arrives in one read. It gets 200 when the link delivers 5, CR LF, hel in one read and lo, XX, 0, CR LF, CR LF in the next."
- R1 "In a chunked upload, the data of every chunk must be followed by CR LF. Any other bytes there make the upload malformed, and a malformed upload gets 400."
- R2 "The answer must not depend on how the bytes are split into reads. The same bytes must get the same answer, and an accepted upload must store the same body and trailers, whether they arrive in one read, in two or three reads, or one byte at a time, wherever the splits fall."
- R3 "Uploads that are accepted today when they arrive in one read must still be accepted, with their chunk extensions and trailers as before."
- R4 "The body size limit still applies: an upload over it must get 413 as soon as the station can see it is too big, without waiting for the rest of the upload."

Rig: a `Moorline::Connection` fed one string per read (no sockets), the
public upload head (POST /v1/readings, chunked), default limits except where
a test names one. The outcome of a run is the list of requests it returned
(body and trailers) and the status of the error that stopped it. A split
passes when its outcome equals the one-read outcome of the same bytes (R2
"the same answer ... the same body and trailers"). Error classes and messages
are not compared, only statuses (the ticket speaks of 400 and 413). Chunk
extensions are checked in one read only (R3 "as before"), since the ticket
only promises they keep working.

Splits: "every two-read split" is every cut point from the first byte of the
request to the last; "three-read splits" is every pair of cuts with both cuts
from the last byte of the head on; "byte by byte" is one read per byte.

Malformed endings (R1, 11 cases): two stray bytes (the ticket's own example),
CR then a wrong byte, a wrong byte then LF, LF alone, no ending at all, CR CR,
the fault on a second chunk, on a one-byte chunk, data one byte longer than
its size, the fault before trailers, and LF CR after a good chunk.

| Hidden test | Public | What it checks | Ticket |
| --- | --- | --- | --- |
| test_malformed_endings_rejected_in_every_two_read_split | no | each of the 11 cases gets 400 in one read and 400 in every two-read split | R1, R2, S1, S3 |
| test_malformed_endings_rejected_in_three_read_splits | no | the same 11 cases, 400 in every three-read split | R1, R2 |
| test_malformed_endings_rejected_byte_by_byte | no | the same 11 cases, 400 byte by byte | R1, R2 |
| test_reads_cut_inside_a_chunk_ending | no | a valid body cut between CR and LF, cut just before CR, and with CR alone in the middle read is accepted as in one read; 3 malformed endings get 400 at those cuts and at a cut 2 bytes into the data with the middle read running to the CR | R2 ("wherever the splits fall"), R1 |
| test_valid_uploads_same_in_every_two_read_split | no | 8 valid uploads (hex sizes, CR and LF inside data, one-byte chunks, leading zeros, extensions, trailers, a readings batch) decode to the expected body and trailers in one read, and every two-read split gives the same body and trailers | R3, R2 |
| test_valid_uploads_same_in_three_read_splits | no | the same uploads, every three-read split | R3, R2 |
| test_valid_uploads_same_byte_by_byte | no | the same uploads, byte by byte | R3, R2 |
| test_extensions_and_trailers_kept_in_every_split | no | an upload with token, quoted (holding a ";") and bare extensions and a trailer: in one read body, trailers and extensions as today; every two-read split and byte by byte give the same body and trailers | R3, R2 |
| test_other_bodies_same_in_every_split | no | 4 bodies malformed in other ways (size not hex, empty extension name, trailer without colon, size line ended by LF alone) and a chunk-size line exactly at and one byte over a 16-byte line limit: every two-read split and byte by byte give what one read gives | R2 ("the same bytes must get the same answer") |
| test_size_limit_in_every_split | no | 10 body bytes with a 9-byte limit: 413 in one read, every two-read split and byte by byte; with a 10-byte limit accepted as helloworld in all of them | R4, R2 |
| test_oversized_upload_refused_before_it_ends | no | the same upload with no last chunk ever sent and a 9-byte limit: 413 in every two-read split and byte by byte, although the upload never ends | R4 ("without waiting for the rest") |
| test_session_gives_the_same_status_for_every_split | no | through `Moorline::Session` and `Tidewell::IngestApp`: a two-reading batch gets 200 and stores 2 readings in every two-read split and byte by byte; the same batch with XX after its data gets 400 and stores nothing in all of them | S1, S2, R1, R2 |

Public tests (`tests/public/test_moorline.rb`, also in the grade suite): the
request line and headers over two reads, a Content-Length body over three
reads, a chunked body with an extension and a trailer in one read, a chunked
body cut inside its data, chunk data without CR LF rejected in one read, the
same rejected when cut inside the data (the ticket's example, the only one
the stub fails), the body limit giving 413 in one read, and the session's 200
and 400.

Not checked, because the ticket does not ask for it: error classes and
messages, the size limit on Content-Length bodies, header and request-line
limits, pipelined requests, the Tidewell query endpoints and CSV parsing, and
which trailers are ignored.
