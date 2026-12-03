# `internal/auth` — credentials, site login, chat JWTs

Read with `docs/site-login-endpoints.md` (the site contract this
package and its `httptest` fakes follow) and ADR 0001, 0003, 0004.

## `Site`: the cookie jar and the CSRF dance

`Site` wraps the site's `/api/v1/auth` routes with one in-memory cookie
jar per run: `Login` and `TwoFactor` for the first run, `ServiceToken`
for every mint after.

Every POST reads `XSRF-TOKEN` from the jar right before sending because
the site rotates it on each completed login step. A jar with no token
primes itself with a guest `GET auth/me`; a 419 re-primes and retries
once.

`NewSite` refuses plaintext off loopback and never follows a redirect.
`Site.CheckChatURL` requires wss and the site's domain for the chat URL
before anything is minted.

## `Login`: the interactive flow

`Login` owns the prompts:

- Wrong credentials re-ask the password.
- Three wrong codes or a stale challenge restart at the code prompt.
- An empty password goes back to the identity, never sent: it would
  only burn a limiter hit.
- Lockout and an undeliverable code exit with the site's message.
- A six-character code goes as `code`, anything else as
  `recovery_code`.

## Minting and signing out

`ServiceTokenMinter` is the `Minter` the client uses. A 401 from it is
`ErrSignedOut`, which the client turns into a stop and the TUI into an
exit with `run ngchat login`.

`Logout` is `POST auth/logout` with the jar: it revokes the device's
token rows on the site, which is what makes a copied cookie dead. The
CLI runs it before clearing local copies and exits non-zero if the site
did not answer.

## `Store`: what is persisted and where

`Store` persists only the `ng_remember` value: OS keyring, with a
`0600` file fallback written by atomic rewrite so an existing file's
mode is repaired. One key per site (`Site.CredentialKey`, ADR 0004);
the v0.1 cookie-header slot is deleted on sight.

When the keyring refuses a `Save`, the one line naming the file goes to
`Store.Notices` (stderr when nil); the TUI points it at its login form
so nothing is written under the alt screen.

`Load` reads the file before the keyring, so a value saved to the file
while the keyring was locked wins over whatever the keyring still holds
once it opens.

`Load` and `Delete` report a keyring that gave no answer as
`ErrKeyringUnavailable` rather than "not found" or success, so nothing
infers absence from it: the chat path treats it as a fresh login,
logout as a failure.

## Testing against the real keyring

The default tests never touch the OS keyring: they swap the `kr`
backend for a failing fake and exercise the file fallback. The one
test that does touch it, `TestKeyringRoundTrip`, sits behind its own
build tag so neither `go test ./...` nor `-tags e2e` runs it:

```sh
go test -tags keyring -run TestKeyringRoundTrip -count=1 -v ./internal/auth
```

It saves, loads and deletes the throwaway slot `ngchat-keyring-test`
under service `ngchat` through `Store`, reading each backend directly
so a silent file fallback fails it instead of passing. Cleanup removes
the item even on failure; a run killed mid-test leaves at most that one
item, which the next run clears. With no keyring (headless Linux, CI
without a Secret Service) it skips and says why.

On macOS it cannot redirect the fallback file: the login keychain is
found through `HOME`, so overriding it breaks every write. It uses the
real config dir there, read-only for the throwaway key.
