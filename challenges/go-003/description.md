Clients that retry quickly never get back in, and Retry-After is too short.

Our search rule is 60/min with a burst of 5. A client that used its burst
and then retried every 700ms was refused for as long as it kept retrying,
while a client that waited quietly got back in after a second. A bucket
must earn one token per interval (1s for 60/min, 6s for 10/min) however
often the client asks in between: refused requests and the sweep must not
delay the next token, and each token is let through on the client's first
request after it comes back.

Tokens stop at burst, and time a bucket spends full earns nothing: once a
full bucket is taken from, its next token comes one interval later.

Retry-After (the header, and retry_after in the 429 body) must be the time
until the refused request would be let through, in whole seconds rounded
up, so a client that retries after exactly Retry-After seconds gets in.
