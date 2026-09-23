# Brief P3-15c: default avatar colours never show

Review in headless Chrome: every default avatar renders grey (`--raised`), in the header and on the profile.

1. In `style.css` the `.avatar-c0` to `.avatar-c11` rules come before `.avatar{...;background:var(--raised)}`; same
   specificity, so the later grey wins. Make the colour classes win regardless of order (for example
   `.avatar.avatar-cN`), and keep grey only for an avatar with no colour class.
2. The profile page renders `class="avatar avatar-large "` with no colour class: the profile's user colour is not passed
   to the template. Every place an avatar renders (header, profile, Settings preview) must carry that user's
   `avatar-cN` class; a custom picture keeps the colour class underneath too.

Tests: the rendered header, profile and Settings avatars carry `avatar-c<N>` for the user's stored colour (use a user with
colour 7 to avoid passing by accident with 0), and the CSS rule for a colour class out-specifies `.avatar`. Same rules;
clean-environment `go vet ./...` and `go test -count=1 ./...`; report changes per file.

## Also: smooth page changes (owner approved, 2026-09-23)

3. Add cross-document view transitions to `style.css` (CSS only, no script): `@view-transition { navigation: auto; }`,
   with the root cross-fade shortened to 150 ms (`::view-transition-old(root), ::view-transition-new(root)
   { animation-duration: 150ms; }`), and disabled under `@media (prefers-reduced-motion: reduce)`. Browsers without
   support ignore it. The inline stylesheet hash from P3-15b must still match (it is computed from the bytes, so only
   check the test still passes).
