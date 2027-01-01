---
title: Arch repository signing
weight: 36
---

Signing is optional. Start with an unsigned local staging artifact; a hosted public repository is a separate publication step. No producer needs a private key, and pull request builds never receive one.

## 1. Hydrate or enable signing

For a new receiver (substitute your repository and source):

~~~sh
pull-packager hydrate repository --target arch \
  --repository owner/arch-packages --sources owner/application \
  --output arch-packages
~~~

This creates an unsigned staging workflow with its signing settings commented out. No GitHub environment, secret or vault is necessary. Alternatively, add --arch-signing required to generate the enabled version, but configure credentials before running it.

For an existing hydrated repository, edit .github/workflows/arch-repository.yml. Uncomment the environment line in the index job and all four ARCH_SIGNING_* lines in its index step, retaining the indentation:

~~~yaml
    environment: arch-signing
~~~

~~~yaml
          ARCH_SIGNING_MODE: required
          ARCH_SIGNING_KEY: ${{ secrets.ARCH_SIGNING_KEY }}
          ARCH_SIGNING_PASSPHRASE: ${{ secrets.ARCH_SIGNING_PASSPHRASE }}
          ARCH_SIGNING_FINGERPRINT: ${{ vars.ARCH_SIGNING_FINGERPRINT }}
~~~

To return to unsigned **local staging**, comment the same five lines out again. Never downgrade a live signed channel. Once enabled, missing key/fingerprint, partial configuration, or signing failure stops the workflow. An unencrypted key does not require a passphrase, but a passphrase-protected key is recommended.

Generated editable files carry a hydration schema and the version of the Pull Packager binary that generated them. The Action version selected with --version is independent of this provenance. To upgrade an existing repository, hydrate into a new directory, compare the headers and review the differences rather than overwriting your customizations.

## 2. Create a dedicated signing identity

Already have a suitable dedicated signing identity in Bitwarden? Skip key generation and use the existing-item path in step 4; set `repo=owner/arch-packages` in Bash before step 3. Only reuse a signing identity where its trust scope is appropriate.

These commands assume Bash, GnuPG, OpenSSL, jq, authenticated GitHub CLI, and (for the vault option) authenticated Bitwarden CLI. Run them on your trusted local machine, not in a repository, CI, or shared terminal. Do not enable shell tracing. Use a separate distribution identity, not your personal GPG key.

~~~bash
set -euo pipefail
umask 077
repo=owner/arch-packages
uid="Arch package signing ($repo) <packages@example.org>"
# Change the email to your distribution contact address.
work=$(mktemp -d)
export GNUPGHOME="$work/gnupg"
mkdir -m 700 "$GNUPGHOME"

# A random passphrase; the file is private and never printed.
openssl rand -hex 32 > "$work/passphrase"

# Certification-only primary, then a dedicated signing subkey.
gpg --batch --pinentry-mode loopback --passphrase-file "$work/passphrase" \
  --quick-generate-key "$uid" rsa3072 cert 2y
fingerprint=$(gpg --batch --with-colons --list-secret-keys |
  awk -F: '$1=="fpr" && !seen {print $10; seen=1}')
test -n "$fingerprint"
gpg --batch --pinentry-mode loopback --passphrase-file "$work/passphrase" \
  --quick-add-key "$fingerprint" rsa3072 sign 1y
printf '%s\n' "$fingerprint" > "$work/fingerprint"

# Export the CI subkey, the public identity, and an offline primary backup.
gpg --batch --pinentry-mode loopback --passphrase-file "$work/passphrase" \
  --armor --export-secret-subkeys "$fingerprint" > "$work/signing-subkey.asc"
gpg --batch --armor --export "$fingerprint" > "$work/signing-key.asc"
gpg --batch --pinentry-mode loopback --passphrase-file "$work/passphrase" \
  --armor --export-secret-keys "$fingerprint" > "$work/offline-primary.asc"
test -s "$work/signing-subkey.asc"
test -s "$work/signing-key.asc"
test -s "$work/offline-primary.asc"
printf 'Primary fingerprint: %s\n' "$fingerprint"
~~~

Keep the full primary export, revocation certificate, and its passphrase in an offline encrypted backup before cleaning up. For example, with an encrypted removable backup mounted:

~~~bash
read -r -p 'Mounted encrypted backup directory: ' backup_dir
test -d "$backup_dir"
backup="$backup_dir/$fingerprint"
mkdir -m 700 "$backup"
install -m 600 "$work/offline-primary.asc" "$work/passphrase" \
  "$GNUPGHOME/openpgp-revocs.d/$fingerprint.rev" "$backup/"
install -m 600 "$work/signing-key.asc" "$work/fingerprint" "$backup/"
test -s "$backup/offline-primary.asc"
test -s "$backup/passphrase"
test -s "$backup/$fingerprint.rev"
~~~

Verify the backup and keep it offline. Do not upload the full primary export or revocation certificate to Actions. CI gets only the dedicated secret signing subkey. Plan subkey rotation before its one-year expiry and distribute the public key and independently verified primary fingerprint before public deployment.

## 3. Create a protected GitHub environment

Use the following for a **new** environment; if the environment already exists, inspect its settings and branch policies with gh api before changing anything. Do not overwrite existing approval rules. These commands restrict deployments to the repository's default branch; optional approval rules may be added separately.

~~~bash
default_branch=$(gh repo view "$repo" --json defaultBranchRef --jq '.defaultBranchRef.name')
gh api --method PUT "repos/$repo/environments/arch-signing" --input - <<'JSON'
{"deployment_branch_policy":{"protected_branches":false,"custom_branch_policies":true}}
JSON
gh api --method POST "repos/$repo/environments/arch-signing/deployment-branch-policies" \
  -f name="$default_branch" -f type=branch
gh api "repos/$repo/environments/arch-signing/deployment-branch-policies"
~~~

The credentials belong to this environment, never to application repositories. The commands require administrative access to the receiving repository and GitHub support for environment branch restrictions.

## 4. Store and install the credentials

Choose either the Bitwarden workflow (recommended for recovery and reuse) or direct installation from the generated files. Both configure the same protected environment.

### Option A: Bitwarden vault, then install from a selected item

Unlock your existing vault. The following creates an encrypted Secure Note containing the CI subkey and custom fields for its passphrase and fingerprint; it prints only the new item ID. Use a distinct vault item per repository or signing identity. The offline primary backup is deliberately excluded.

~~~bash
export BW_SESSION="$(bw unlock --raw)"
bw sync
item_id=$(bw get template item |
  jq --arg name "Arch signing: $repo ($fingerprint)" \
     --rawfile key "$work/signing-subkey.asc" \
     --rawfile pass "$work/passphrase" \
     --arg fpr "$fingerprint" \
     '.type=2 | .name=$name | .secureNote={type:0} | .login=null |
      .notes=$key | .fields=[
        {name:"signing-passphrase",type:1,value:($pass|sub("\n$";""))},
        {name:"primary-fingerprint",type:0,value:$fpr}
      ]' |
  bw encode | bw create item | jq -er '.id')
printf 'Bitwarden item ID: %s\n' "$item_id"
~~~

Later, or when configuring another authorized receiver, list the named items and choose the correct one by ID. Verify the chosen fingerprint against your trusted public key rather than relying on the item name alone.

~~~bash
if [[ -z "${BW_SESSION:-}" ]]; then
  export BW_SESSION="$(bw unlock --raw)"
fi
bw sync
bw list items --search 'Arch signing:' | jq -r '.[] | [.name,.id] | @tsv'
read -r -p 'Signing item ID: ' item_id
fingerprint=$(bw get item "$item_id" |
  jq -er '.fields[] | select(.name=="primary-fingerprint") | .value | select(length>0)')
printf 'Selected primary fingerprint: %s\n' "$fingerprint"
# Confirm this fingerprint before the following uploads.
bw get item "$item_id" | jq -er '.notes | select(length>0)' |
  gh secret set ARCH_SIGNING_KEY --env arch-signing -R "$repo"
bw get item "$item_id" |
  jq -er '.fields[] | select(.name=="signing-passphrase") | .value | select(length>0)' |
  gh secret set ARCH_SIGNING_PASSPHRASE --env arch-signing -R "$repo"
gh variable set ARCH_SIGNING_FINGERPRINT --env arch-signing -R "$repo" --body "$fingerprint"
bw lock
unset BW_SESSION
~~~

The vault item is a recovery copy of the signing subkey. Avoid sharing its private material between unrelated receivers; generate separate signing identities or subkeys as appropriate.

### Option B: Install directly from the private working directory

If not using the vault, first ensure your encrypted offline backup includes everything needed to recover the subkey. Then:

~~~bash
gh secret set ARCH_SIGNING_KEY --env arch-signing -R "$repo" < "$work/signing-subkey.asc"
gh secret set ARCH_SIGNING_PASSPHRASE --env arch-signing -R "$repo" < "$work/passphrase"
gh variable set ARCH_SIGNING_FINGERPRINT --env arch-signing -R "$repo" --body "$fingerprint"
~~~

After either path, check secret/variable names (not contents):

~~~bash
gh secret list --env arch-signing -R "$repo"
gh variable list --env arch-signing -R "$repo"
~~~

Keep the public key and fingerprint for clients. If you generated a new key in step 2, once you have verified the offline backup and any vault entry, clean up the temporary directory:

~~~bash
gpgconf --kill all
unset GNUPGHOME
rm -rf -- "$work"
unset work
~~~

## 5. Stage and verify

Commit the enabled workflow on the reviewed default branch only, then dispatch it:

~~~bash
gh workflow run arch-repository.yml -R "$repo" --ref "$default_branch"
gh run list -R "$repo" --workflow arch-repository.yml --limit 5
~~~

Download the successful run's arch-repository-x86_64 artifact using gh run download RUN_ID -R "$repo" -n arch-repository-x86_64. It contains the native package archives, repo-add databases, signatures, public key and primary fingerprint. Verification uses a fresh native pacman environment. No artifact is uploaded to Git, GitHub Pages, or a public package host.

Before exposing a public feed, establish its HTTPS URL, signing continuity, key rotation/revocation, retention, rollback and signed install/upgrade tests. Do not configure pacman to bypass signatures on a public feed.

References: [GnuPG key management](https://www.gnupg.org/documentation/manuals/gnupg/OpenPGP-Key-Management.html), [GitHub deployment environments](https://docs.github.com/en/rest/deployments/environments), [deployment branch policies](https://docs.github.com/en/rest/deployments/branch-policies), [Bitwarden CLI](https://bitwarden.com/help/cli/).
