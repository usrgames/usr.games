# Keys

Every release of a usr.games program is signed, so that `tty1` and the installer can refuse one that is not. This page says what signs a release, how to check one yourself, and what happens when a key changes.

## The two keys

**The root key** stays with the studio and offline. It signs one thing only: the certificate of the release key. Its public half is `site/etc/allowed_signers`, served at `usr.games/etc/allowed_signers`. Its fingerprint:

```
SHA256:ftIfXrwCCHVZunpdo7y85JGaI1Gl1TdoP4RDicQhXSI
```

**The release key** signs each release's manifest, the list of a release's files with their hashes. It lives in the `release` environment of each repository that releases, where a tag `v*` and a person's approval are needed before a run can use it. The root vouches for it in a certificate, `site/etc/release-cert.pub`: for the identity `release@usr.games`, for one year.

So a player holds one thing, the root's public key, and it does not change when the release key does. `tty1` has it built in, and the installers, `site/install.sh` and `site/install.ps1`, carry it written in; a test holds each to `allowed_signers`.

## Check a release by hand

Every release holds `manifest.json`, which names each of its files with its size and SHA-256, and `manifest.json.sig`, the signature of that manifest. A stock `ssh-keygen` checks it, with the list from this site:

```sh
curl -fsSLO https://usr.games/etc/allowed_signers
ssh-keygen -Y verify -f allowed_signers -I release@usr.games -n release@usr.games -s manifest.json.sig < manifest.json
```

It answers `Good "release@usr.games" signature` or it refuses. Then check each file you downloaded against its hash in the manifest.

A signature is refused if the file changed, if it was made for any other purpose than a release, if its key has no certificate from the root, or if that certificate has ended.

## Each year: renew

The certificate is inside every signature, so a release stops checking out on the day its certificate ends. A test in this repository starts failing a month before that day. Then:

1. With the root key, sign a new certificate for the release key, with the next serial number:

   ```sh
   ssh-keygen -s root -I "usr.games release YYYY-MM" -n release@usr.games -V +52w -z N -O clear release.pub
   ```

2. Replace `site/etc/release-cert.pub` with it, in a pull request. The test checks that the root signed it.
3. In each repository that releases, sign the latest release again, so that it carries the new certificate: run its release workflow by hand on that release's tag, with `again` ticked, and approve it. For a game whose source is private, that is the workflow of its release repository, `usrgames/NAME.6`. A program released since the renewal needs nothing.
4. Sign again the copies of releases this repository's tests keep, in `internal/sitecheck/testdata/releases`: for each, `ssh-keygen -Y sign -f release-cert.pub -n release@usr.games manifest.json` with the release key beside its certificate, and replace its `manifest.json.sig`. The manifests stay as they are.
5. Make the hand-over token again, which ends with the old certificate: a fine-grained token whose owner is `usrgames`, for the release repositories only, that may read and write their contents and their actions, ending with the new certificate. Put it in each private game's repository as the secret `HANDOVER_TOKEN`, then delete the old one. Without it, a private game's release stops at its hand-over, before anything is signed.
6. Once every latest release carries the new certificate (step 3), raise `leastSerial` in `internal/release` of `tty1` to the new serial, N, and release `tty1`. From then on each `tty1` released refuses every certificate from before it. Not before step 3: a `tty1` with the floor raised refuses every release still signed under the old certificate.

The workflow that builds, signs and tries every release, and the manifest's format, are in [RELEASES.md](https://github.com/usrgames/.github/blob/main/RELEASES.md) of `usrgames/.github`.

## Replace the release key

Do it at once if the key may have been seen by anyone, and whenever a renewal is a good moment for it.

1. Make a new key: `ssh-keygen -t ed25519 -N "" -C "usr.games release" -f release`.
2. Sign its certificate with the root, as above.
3. Put the new key in the `release` environment of each repository, as the secret `RELEASE_KEY`.
4. Replace `site/etc/release-cert.pub`, sign each latest release again, and raise `tty1`'s smallest serial, as a renewal does in its steps 3 and 6.

Nothing a player holds changes.

## If a key is lost or taken

| What happened | What it means |
|---|---|
| The release key is lost | Nothing is at risk. Replace it. |
| The release key is taken | Replace it at once, with a certificate of the next serial, and raise `tty1`'s smallest serial to it (renew, step 6). A `tty1` released with the raised floor refuses the old certificate at once. One that is never updated still takes it until it ends: there is no list of revoked keys. |
| The root key is lost | No certificate can be signed again. A new root is needed, and every `tty1` has to be replaced by one that knows it. The installers change with `allowed_signers`. |
| The root key is taken | The same, and urgently. |
