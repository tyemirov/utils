# Deployment And Native Preparation Policy

Read this guide for deployment manifests, release, publication, deployment, or native preparation.
Apply each section only when its stated condition applies. Preserve the selected product and platform contracts.

## Selected Manifest Contract

Apply this section when the task changes or validates a selected application manifest.

- Keep the selected application manifest versionless.
- Keep `owner`, `release`, and `lifecycle` as the required baseline fields.
- Place them under `mprlab_resources`. The optional `environment` section selects inputs.
- Use the three catalogs `resources`, `artifacts`, and `targets`.
- Declare provider objects in `resources`. Grant lookup, creation, membership changes and deletion separately.
- Declare build inputs and outputs in `artifacts`. Verify exact `artifacts.imported_images[]` without a build or push. A reusable `artifacts.apple_cloud[]` profile alone schedules no work.
- Declare each independently verifiable result under `targets`. A package, upload or immutable snapshot can finish at publication.
- Bind consumers directly to their typed inputs. Preserve delivery bindings, public names and operation policy when sharing work.
- Keep service graphs and service policy in the selected application manifest. Adapters can operate only on declared services.
- Reject authored `publications`, `publication` references and root `build_profiles`.
- Use explicit identity lists and ordered command lists.
- Apply the current iOS baseline below before the manifest preservation rules.
- Apply the approved source cutover before the manifest preservation rules.
- Use FWD's offline converter on explicitly selected roots. Check the equivalence report and confirm that the selected runtime supports the new declarations before switching.
- After the cutover, keep each accepted field name, type, requirement, and function.
- A field added to an existing shape must be optional.
- A field added to an existing shape must have one canonical default.
- Normalize that default before manifest identity calculation.
- Add a manifest declaration kind only with one closed shape.
- Reject obsolete root collection shapes, unknown fields, and `schema_version`.

### Delivery inputs and evidence

Use a standalone target when delivery itself is the required result. For activation or tester access, specify the delivery in the consuming target.
FWD derives preparation, publication and deployment from one graph. Verify each result independently, including those that share a provider write.

- Give each target its own ID. Set an explicit `binding` in each nested `snapshot`, `bundle`, `assets` or `build`. Built GHCR images default to the registry resource ID. Other standalone deliveries default to the target ID.
- Within one owner and release, share a delivery only when the binding, output, destination, distribution and effective policy agree. Reject conflicting claims before CI or provider effects.
- Put delivery overrides in the delivery input's `operations[]`. Put activation or availability overrides on the outer target. A reference supplies no execution policy.
- Use `targets.gateway_hosting.sites[].bundle` for a controlled website and `targets.jsdelivr.distributions[].assets` for a CDN distribution. Verify delivery before activation. Use `lifecycle.observations.http[]` for standalone URL checks.
- For internal testing, specify the artifact ID, platform and destination in `targets.app_store_connect.testflight[].build` or `targets.google_play.testing[].build`. Reference compatible `resources.test_groups[]` in the target's `test_groups`.
- Use `lifecycle.state: controller` for provider-only testing graphs and declare polling for `managed.resource`. During deployment, verify the group policy, exact build assignment and availability for every audience.

### Current iOS Baseline

The operator selected a fresh iOS contract on September 10, 2026.
Previous iOS adapter acceptance does not constrain this contract.

- Require `build_system: local` and a repository-relative `.mjs` path in `build.ios`.
- Build and sign iOS artifacts locally through the shared native builder.
- Publish the sealed IPA through the shared App Store Connect adapter.
- Reject iOS `.sh` adapters, Xcode Cloud requests, and cloud publication receipts.
- Do not add compatibility dispatch, obsolete aliases, or migration requirements for the removed iOS contract.
- Preserve the declared TestFlight or App Store destination and its export restriction.

This baseline does not authorize removal of stored releases, credentials, or deployment state.

## Static Website Hosting

Apply this section to deployment or publication work for a browser frontend.

- Use GitHub Pages as the production host for each deployable browser frontend.
- Declare the browser frontend with a `github_pages` resource in `.mprlab/deploy/resources.yml`.
- Use `gh-pages` as the publication branch.
- The GitHub Pages repository can differ from the application repository.
- Keep API and service routes on hostnames that differ from the website hostname.
- Reserve the GitHub Pages domain and its `www` hostname for GitHub Pages.
- Treat a container as an artifact source only when its static output goes to GitHub Pages.
- Verify publication through the public website and `/.mprlab-release.json`.
- Run the Governor check after each selected manifest change and before each release, publish, or deploy operation.

## Gateway Lifecycle Execution

Apply this section when the repository uses the selected-manifest lifecycle or owns Gateway infrastructure operations.

- Use the installed `fwd` runtime for application and infrastructure operations.
- Use `make deploy` as the full application operator command.
- Delegate it to `fwd deploy --app-root` for full CI, preparation, publication, and deployment.
- `make deploy` does not replace the pull-request unit-test workflow in `.mprlab/POLICY.md`. Keep that workflow in GitHub Actions.
- When optional `release` or `publish` targets exist, delegate each target to the FWD command with the same name.
- Check the selected version and platform with `fwd version --json`. Review the resolved plan with `fwd app-plan-release` from the application root. Governor checks structure. FWD validates the complete manifest and all three phase policies before effects.
- Use a clean checkout synchronized with the remote default branch. Refresh remote version tags and reuse the tag for that source on retry. A subsequent commit requires the next version.
- Use `release` to prepare outputs and `publish` to verify external deliveries. Disclose and preflight any submission that the build itself performs.
- Use `deploy` to complete missing work and verify every selected result. With no deployment actions, an ordinary invocation finishes at verified publication and preserves runtime graphs without production inventory or state access.
- Check the exact remote `mprlab-publication.json` before CI or assembly. Reuse verified work and observe uncertain provider effects before retrying. Reconcile drift and pending work even when versions match.
- Use `fwd app-deploy-set` only for explicitly selected, published roots with gateway state. Run controller-owned graphs individually. A publication-only member cannot retire active runtime resources or pending cleanup.
- Select local start and stop requirements through [Application Onboarding](AGENTS.PRODUCT.md#application-onboarding).
- Keep `app-release`, `app-publish`, and `app-deploy` as internal manifest policy identifiers.
- Pass the selected application Git root through `--app-root`.
- Use `FWD_EXECUTABLE` for an explicit installed command.
- Preserve application source validation, release policy, resource ownership, private inputs, and sealed receipts.
- Keep each operation and its child calls on one captured runtime package and dependency environment.
- Keep Gateway inventory and private config under `FWD_OPERATOR_ROOT`.
- Use `$HOME/.config/fwd` as the default operator root.
- Select an explicit version with `fwd install --version <version> --repo-root <path>` to change the active runtime.
- For FWD itself, use its source checkout for the `source-release`, `source-publish` and `source-deploy` commands. Its repository CI runs only inside those commands.
- Keep installation, application operations, and operator-controlled production activation as separate gates.

## Manifest Environment Resolution

Use this contract for Gateway lifecycle operations that use a selected manifest.

- Require a literal relative or absolute `environment.source` path when the manifest contains a variable reference.
  This includes public `${NAME}` references, private `variable` entries, and variable references in private `value` expressions.
- A literal-only manifest can omit `environment.source`.
- Use the selected consuming repository as the root for relative paths.
- Do not use a default path or examine other paths for environment files.
- Reject a missing, unreadable, or invalid selected file even for a literal-only manifest.
- Read the selected file once during manifest processing.
- Resolve all variable references in the manifest from the selected file alone.
  Process values cannot supply missing assignments or override file values.
- Reject the manifest if a referenced variable has no assignment.
  Report all missing variable names and their manifest locations together. Include the selected file path when present.
- Validate the configuration before CI, builds, host contact, or provider effects.
- Keep private values out of error messages and public diagnostics.
- Give the validated configuration to subsequent operations.
- Use only the validated configuration in downstream Go, Python, Ansible, and shell operations.
  Do not reread the file or resolve manifest references again.
- Supply deployment, publication, and signing credentials from the validated configuration.
- Keep private configuration values outside public artifacts, plans, receipts, state documents, and logs.
- Keep each selected application's validated configuration separate.
- Validate all selected manifests before application-set effects.
- Use only the selected resources and their specified dependency tree for readiness checks.

The selected manifest owns the deployment specification. Its environment file supplies referenced values.
Tool settings such as `PATH` and `FWD_OPERATOR_ROOT` remain separate from manifest variable resolution.
Provider-native credential stores are provider inputs under their specified contracts.
They cannot supply Gateway configuration that the selected manifest does not include.

## Native Preparation Authority

The operator selected this contract on October 26, 2026.

- Let CocoaPods and Gradle own dependency resolution and native metadata.
- Use ordinary `pod install` for native dependency preparation.
- Keep preparation records limited to application identity, configuration, dependency versions, toolchain versions, and completed command results.
- Do not use file hashes, fingerprints, whole-file comparisons, or lock restoration as readiness gates.
- Verify required native files and their selected application configuration.
- Permit native metadata changes that retain the required configuration.
- Keep asset and plugin freshness outside configuration verification claims.
- Preserve native command failures, signing checks, application versions, build numbers, and provider results.

## Gateway Credential Inputs

Apply this section when Gateway credentials are necessary.

- Find credential references in the selected manifest and resolve them during manifest processing.
- Check missing assignments only in the file selected by `environment.source`.
- Keep certificate and key artifact paths specified in the validated configuration.
- Apply the general Credential Discovery gate in `POLICY.md` before reporting a credential blocker.

## Single Manifest Authority

- Use `.mprlab/deploy/resources.yml` as the only tracked production deployment file for a deployable application.
- Keep local orchestration outside `.mprlab/deploy/` and outside production lifecycle inputs.
- Use only the environment source explicitly selected by the manifest for private file inputs.
- Preserve application source validation and the Gateway-owned lifecycle boundary.
