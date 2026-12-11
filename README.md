# Kiln

Kiln takes a developer's ideas and turns them into changes in the repos that developer works in, with agents doing the work between idea and change. Each idea is a card that becomes one pull request in one repo: agents write its spec, implement it and review it, and the developer approves the spec once, before any code is written. Every developer runs an instance of their own, made of a core on their machine, a proxy in a container that carries the runs' requests to Claude, and one sealed container for each run.

Kiln is still being built; what it has to do first is the POC list in [docs/phases.md](docs/phases.md).

To install Kiln on your own Mac, follow [docs/getting-started.md](docs/getting-started.md): it takes you from nothing to a first card published on your team's repo.

## Starting it

`scripts/kiln-up` does steps 1 to 4 and opens the screen; `scripts/kiln-down` stops the proxy. Run it from a terminal of your own: it refuses to run inside a Claude Code session. It builds each image, and the program, only when its files changed, makes the copy once and fetches its `main`, stops when the source is not at that `main`, and prints neither the upstream nor the credential command. It needs `docker`, `git` and `shasum`, and `jq` when it reads `~/.claude/settings.json`. Its variables:

- `KILN_DATA`: the data directory, `~/kiln-live/data` by default. The program is `kiln` in it.
- `KILN_SOURCE`: the checkout that is built, by default the checkout the script is in. From a checkout with uncommitted changes the program is built without a version. The script stops, before it builds anything, when the checkout's `HEAD` is not `main` of the copy after its fetch, or when it is not a Git checkout.
- `KILN_OFF_MAIN`: none by default; `1` builds a source that is not at `main` anyway. An older program than the store refuses to start or updates itself at once, and one at a commit that is not in the copy never updates.
- `KILN_REPO`: the instance's copy, `~/kiln-live/repo.git` by default.
- `KILN_ORIGIN`: what the copy is cloned from when it is missing, `https://github.com/TheEisbaer/kiln.git` by default.
- `KILN_MODEL`: `claude-opus-5-5` by default. `KILN_IMPLEMENT_MODEL`: none by default.
- `KILN_CLAUDE_UPSTREAM` and `KILN_CLAUDE_CREDENTIAL_COMMAND`: else `.env.ANTHROPIC_BASE_URL` and `.apiKeyHelper` of `~/.claude/settings.json`.
- `KILN_PUBLISH_COMMAND` and `KILN_CHECK_RESULT_COMMAND`: the commands of `--publish-command` and `--check-result-command`, none by default.
- `KILN_SETTINGS`: a settings file of the instance's repos (step 4), none by default. A relative path is made absolute by the script, from the directory it is run in, since `--settings` takes an absolute path. When it is set the script gives it as `--settings`, and `KILN_REPO`, `KILN_ORIGIN`, `KILN_PUBLISH_COMMAND` and `KILN_CHECK_RESULT_COMMAND` are not used; it makes no copy, and fetches `main` into the settings file's copy of Kiln's own repo, read with `jq`.

The steps below are what the script does, and how to do it by hand. Kiln needs a container engine with the `docker` command, and Git. The commands run from the repo's root.

1. Build the images. The toolchain image comes first, since the others are built on it. Building the run image downloads the pinned Claude Code. The way out is needed only with `--spec-hosts`.

   ```sh
   tar -cf - go.mod go.sum images/toolchain |
       docker build --tag kiln-toolchain --file images/toolchain/Dockerfile -
   docker build --tag kiln-proxy --file images/proxy/Dockerfile .
   docker build --tag kiln-wayout --file images/wayout/Dockerfile .
   docker build --tag kiln-run images/run
   ```

2. Build the program `kiln` from `cmd/core`, in the toolchain image with the network off. The lines below build for macOS on arm64; for Linux on x86, use `GOOS=linux` and `GOARCH=amd64`.

   ```sh
   docker run --rm --network none --volume "$PWD:/src:ro" --workdir /src \
       --env GOOS=darwin --env GOARCH=arm64 --env CGO_ENABLED=0 \
       kiln-toolchain sh -c 'go build -trimpath -o /tmp/kiln ./cmd/core && cat /tmp/kiln' >kiln.new &&
       chmod +x kiln.new && mv kiln.new kiln || { rm -f kiln.new; false; }
   ```

   Build from the head of `main`: a program older than the store refuses to open it, and the core then does not start. `kiln` with no arguments prints its commands and their flags.

3. Make the instance's copy of the target repo, a bare clone. Runs start from its `HEAD`, which must be `main`. While it runs, the core fetches `main` from the copy's `origin`, at most once in 30 seconds, before it starts a run or publishes a card, and under `kiln launch` also while it has nothing else to do, so that an update is seen. The fetch asks nothing: ssh runs in batch mode with no terminal, so a key with a passphrase needs an agent. A fetch that fails is printed, and the `main` that is there is used.

   ```sh
   git clone --bare <target repo> <bare repo>
   ```

4. Start the instance with the launcher, `kiln launch`, and the flags of the core. The core reads two variables, and does not start without them. `KILN_CLAUDE_UPSTREAM` is the upstream, Claude's API or a service in front of it, as an http or https URL. `KILN_CLAUDE_CREDENTIAL_COMMAND` is a command that prints a credential, the same contract as Claude Code's key helper.

   ```sh
   KILN_CLAUDE_UPSTREAM=<url> KILN_CLAUDE_CREDENTIAL_COMMAND='<command>' \
       ./kiln launch --data <dir> --repo <bare repo> --model <model id>
   ```

   The launcher starts `kiln core` with those flags and the same environment. Every core first compares the store, the container engine and the Git host, with the screen served, and acts only after that; until then the screen refuses moves. The launcher starts the core again after a crash, after 1 second and then up to 60 seconds. A core that ends before that comparison, or ends with 0, as on Ctrl-C, ends the launcher. `kiln core` is the command the launcher starts, and it can also run alone with the same flags.

   Under `kiln launch`, once `main` of Kiln's own repo has moved past the version the running core was built from, the core updates itself. It first builds `kiln-toolchain` from `main`'s head under the tag of its first 12 hex digits, `kiln-toolchain:<tag>`, from the engine's cache when nothing changed, and then the program of that head in it, sealed, into `<dir>/programs/kiln-<commit>`. Then it stops acting, copies the store beside its own version as `<dir>/programs/kiln-<version>.db`, or `kiln-by-hand.db` for a program built by hand, and asks the launcher to replace it. The runs in flight go on in their containers. After a failed update the previous program puts that copy back before it opens the store, says why, and does not update to the same commit again until `main` moves on. It also turns automatic merging off: a review that passes then waits for you under approval instead of being published. "Turn automatic merging on" on the screen ends this, and with `main` still at that commit it tries the update again. When the images' files changed (`images/`, `cmd/proxy/`, `cmd/wayout/`, `go.mod`, `go.sum`), or always for a core built by hand, which cannot tell, it builds `kiln-proxy`, `kiln-wayout` and `kiln-run` too, after the toolchain and before the program, each under `<name>:<tag>` as in step 1, the proxy and the way out with no network. None is tagged under its plain name: the new core does that after it has reported healthy, before it keeps the proxy, so after a failed update the previous core still finds its own images. The images of the version before stay in the engine untagged, and the update removes the 12-digit tags of versions more than one step back. Step 2 is the first install only. A core built by hand updates once one of its cards has merged since it started. A core without a launcher never updates, and says so once. If the launcher itself was killed while it put a copy back, the copy can be put back by hand, with Kiln stopped: `cp <dir>/programs/kiln-<version>.db <dir>/store.db && rm -f <dir>/store.db-journal`.

   The core keeps the proxy, the container `kiln-proxy` on the network `kiln`: one that runs with the image `kiln-proxy` as it is now and the same upstream is kept, so that the runs in flight keep it, and any other is replaced. The proxy starts without a credential. The core runs the command with `sh -c` in the data directory, with no standard input and for at most 30 seconds, and gives what it prints to the proxy inside the proxy's container, never through a port: at its start, before any run, then five minutes after each success, and at once when a run it follows shows that the upstream refused the credential. When the command fails, runs out of time or prints nothing, the core says so once with the command's standard error, the screen says "Paused" at the top with the reason, and no run starts until the command succeeds again, which is tried every 30 seconds; the runs in flight go on. The developer can also pause the instance from the toolbar's pause button: no run starts until they resume it, whatever the credential does, and the runs in flight go on. A proxy that the core finds stopped or gone, when it gives the credential or before it starts a run, as after a restart of the container engine, is started again and given the credential at once; if that fails, the screen says why, and both are tried again every 30 seconds. The command's standard output is never printed or kept.

   A run that fails is run once more by itself; a second failure in a row in the same stage puts the card under "needs you". A run whose container never starts, or stays paused, restarting, being removed or dead, for 5 minutes, and one whose instruction or `documents.tar` was removed from the data directory, is ended as failed and goes the same way. A run the upstream refused the credential to is run again once the pause ends, and does not count.

   `--data` is the instance's data directory, which is made if it is missing. `--model` is the exact model identifier for spec runs. It also applies to implement and review runs, unless `--implement-model` or `--review-model` names another. An implement run uses the model its approved spec names on its line `Model for implement:`, if it is one of the three the spec instruction allows; otherwise `--implement-model`, or `--model` without it. After a send-back an implement run uses `claude-opus-5-5`, whatever its spec names. `--spec-hosts` names the hosts a spec run may reach. It is none by default, and `*` stands for every public host. `--runs` is the most runs in flight at once, 3 by default and from 1 to 8. Ctrl-C ends the core. The runs it was following go on in their containers.

   `--publish-command` is the developer's own command that publishes a card, run with `sh -c` in the data directory; empty, the default, no card is published, and a card whose review passed waits on the screen. Kiln holds no key and no token for the Git host: the command does, and lives outside the repo. When a card's review passes, the core publishes it by itself: it puts the change onto the present `main` of the card's repo as one commit and runs the command, for at most five minutes, with no standard input and with these variables:

   - `KILN_CARD`: the card's ID.
   - `KILN_REPO`: the instance's copy of the card's repo.
   - `KILN_COMMIT`: the commit to publish, also kept under `refs/kiln/publish/card-<id>`.
   - `KILN_BRANCH`: the branch to push it to, `card/<id>-<name>`.
   - `KILN_TITLE`: the pull request's title.
   - `KILN_TEXT_FILE`: a file with the pull request's text.
   - `KILN_WORKFLOW_YES`: `1` if the change touches a file under `.github/workflows/` and the developer said yes to it on the screen; unset otherwise.
   - `KILN_WORK_ITEM`: the card's work item number, a whole number from 1; set only when the card has one. A command that links it does so also when the pull request exists already, since the core runs it again after main moved.

   Exit status 0 means published, and the last line of standard output that starts with `https://` is the pull request's address. Any other status puts the card under "needs you" with the command's standard error, and the developer can publish again; the command may be run again for the same card and commit, and copes with a branch or a pull request that exists. A change that touches a file under `.github/workflows/` waits on the screen until the developer presses "Publish" and says yes to its workflow files. Once the change is in the card's repo's `main` after a fetch, the card is done as merged.

   `--check-result-command` is the developer's own command that reads the check of a pull request on the Git host, run with `sh -c` in the data directory; empty, the default, no check is read. For every card at the Git host with a pull request the core runs the command of the card's repo at once, and then at most every two minutes, never twice at once for one card, for at most one minute with its process group, with no standard input, and with the core's environment without any name that begins with `KILN_`, plus two: `KILN_COMMIT`, the published commit, and `KILN_SINCE`, the card's feedback mark, in UTC as `YYYY-MM-DDTHH:MM:SSZ`, cut to the second, `1970-01-01T00:00:00Z` for a card without one. Nothing else is told. Exit status 0 with the last line `pending`, `passed`, `failed`, `closed`, `review` or `expired` is a result; no check yet for the commit is `pending`. `pending` and `passed` change nothing. `failed` sends the card back to implement by the rule, as a send-back: what the command printed before that line is the check's output, of which the end is kept, at most 16 KiB from a line start. It goes into the card's history and is told to the implement run, which starts from the card's branch; review and publishing then run as before. A card that was sent back twice already waits in implement for you instead. `closed` says that the published commit's pull request was closed without a merge and that no pull request of the commit is open or merged. The card then waits for you in review with the reason `its pull request was closed without a merge`: publish it again, which opens a new pull request, send it back to implement, or drop it. It is not a send-back. A `closed` for a commit that is no longer the published one changes nothing, and one for a change that is in `main` already closes the card as merged. What the command printed before `closed` is kept nowhere. `review` says that the published commit's pull request has feedback from a person at or after `KILN_SINCE`: on GitHub a review that requests changes or comments (by `submitted_at`), a comment on a line or a comment on the pull request (by `created_at`, not by the time it was last edited), by a user of type `User`; on Azure DevOps a thread with a comment of type `text`, not deleted, published at or after `KILN_SINCE`, or a vote of "waiting for author" (-5) or "rejected" (-10) dated by its `VoteUpdate` thread, since a reviewer's vote itself carries no time. What the command printed before `review` is the feedback, one block per comment: its author, its file and line when it has them, and its text; it is kept as a failed check's output is. A comment that can be answered has, after its heading, a line of its own `Reply-To: <token>`, with a token of 1 to 100 letters, digits and `._:/-` that names the comment for the repo's reply command (below); a comment without one gets no reply. The card then waits for you in review with the reason `a reviewer commented on its pull request` and the feedback on its page. It is not a send-back, and its publication stays. Send it back to implement, whose run is told the feedback and your note, if any, and once its review passes the update is published to the same pull request without a new approval; send it back to spec; drop it; or answer at the Git host yourself and put it "Back to the Git host", which changes nothing there and waits for the Git host again with the same pull request. After a send-back to implement, before that run starts the core runs the command once more with the card's mark, and the comments it prints then are told to the run after the first ones, shown in the card's history, and move the mark. A failure of that read is said once on the core's error output and leaves the run told the first comments only. The comments from before "Back to the Git host" are told to no later implement run; only newer feedback is. The mark is set to the start of the check that read the feedback, and to the time of "Back to the Git host", so the command is told only what is newer. A `review` for a commit that is no longer the published one changes nothing, and one for a change that is in `main` already closes the card as merged. `expired` says that every blocking build the pull request still needs has expired, which the Git host does not queue again by itself; what the command printed before it names the builds and is kept as a failed check's output is. The card then waits for you in review with the reason `the pull request's builds expired because main moved; queue them on the Git host` and the builds on its page. It is not a send-back, and its pull request and mark stay. Queue the builds on the Git host, and the core puts the card back to the Git host by itself on the next check that prints anything else; meanwhile you can send it back to implement or to spec, or drop it. Kiln queues nothing. An `expired` for a commit that is no longer the published one changes nothing, and one for a change that is in `main` already closes the card as merged. The command prints one last line, so the order is its own to keep: `closed` over `review`, `review` over `failed`, `failed` over `pending`, `pending` over `expired`, and `expired` over `passed`; a merge, which the core finds itself, wins over all. Kiln's only comments are the replies of the repo's reply command (below), and the command leaves them out: on Azure DevOps they are by the pull request's creator, whom the shipped command leaves out already; on GitHub replies posted with the app's installation token are by a user of type `Bot`, which the `User` rule leaves out, and a reply command that posts with your own token is left out by leaving out your own login. On a public repo anyone's comment counts, so have the command count only the comments of `author_association` `OWNER`, `MEMBER` or `COLLABORATOR`, and leave out your own login, so that your answers after "Back to the Git host" do not bring the card back; on Azure DevOps leave out the signed-in user's own comments. A failed check for a commit that is no longer the published one changes nothing, and one for a change that is in the card's repo's `main` already closes the card as merged. Anything else, another last line, another status or a command that runs too long, changes nothing and is said once on the core's error output, with at most 2 KiB of the command's standard error, which goes nowhere else. The command holds what reading the check and the repo's pull requests needs, read-only, and lives outside the repo: owner and repo are fixed in it, `KILN_COMMIT` is 40 lowercase hex digits and is only ever quoted, and standard output carries only the check's output and the result, never a token. On GitHub, the check runs of a commit are listed with a GitHub App token, not a fine-grained personal token. The runs of `check.yml` by `head_sha`, and their job logs, can be read with a fine-grained token that has only "Actions: read" on the one repo; to find a closed pull request by its commit as well, the token also needs "Pull requests: read" on the one repo (none is needed for a public repo), and on Azure DevOps "Code: read". "Pull requests: read" also covers a pull request's reviews and its comments on lines; its comments on the pull request need "Pull requests: read" or "Issues: read" (none for a public repo).

   A repo's `reply_command`, given only in the settings file (below), is the developer's own command that posts a reply under a reviewer's comment on the Git host (ADR 0028); empty, the default, Kiln posts no reply for the repo's cards. Once the update made after your send-back from a reviewer's feedback is published, the core posts, for each entry of the implement run's `## Per comment` with `Done: changed` whose `Reply-To:` names a comment of that feedback, the entry's `Reply:` under that comment, each comment once, by itself. It posts nothing for the other entries, whose comments are yours to answer, and nothing for a round whose update was not published. It runs the command with `sh -c` in the data directory, one reply at a time, at once and then at most every two minutes for each card at the Git host, for at most one minute with its process group, with no standard input, and with the core's environment without any name that begins with `KILN_`, plus three: `KILN_COMMIT`, the published commit, 40 lowercase hex digits; `KILN_REPLY_TO`, the comment's token as the check result command printed it; and `KILN_REPLY_FILE`, a file with the reply's text, which ends with an empty line and the line `_Posted by Kiln, the developer's coding agent, after the update in <the commit's first 12 hex digits>; the developer did not type it._`. Its standard output is ignored. Exit status 0 is posted, and is kept as an entry `Kiln replied on the Git host to the comment <token>` in the card's history. Exit status 3 is a refusal for good, kept as `Kiln did not reply to the comment <token>: <its standard error>`, and that comment is not tried again. Anything else, or a command that runs too long, is said once on the core's error output with at most 2 KiB of its standard error, and tried again two minutes later while the card is at the Git host. The command:

   - posts exactly one reply under the comment that `KILN_REPLY_TO` names, on the pull request of `KILN_COMMIT`, with the file's text;
   - scans that text before posting, as everything Kiln publishes is scanned, for example with `gitleaks stdin`; a hit posts nothing and exits 3;
   - changes nothing else on the Git host: no vote, no thread status (it never resolves a thread), no description, no title, no push;
   - posts nothing, and exits 0, when that comment already has a reply by the same sign-in that holds the whole trailer of this reply, with the 12 hex digits of `KILN_COMMIT` (`_Posted by Kiln, the developer's coding agent, after the update in <12 hex digits>; the developer did not type it._`), so that a repeat after a kill does not reply twice, while a reply after a later update, with another trailer, is posted;
   - holds its own sign-in and lives outside the repo, like the other commands, and never prints a token or a credential on standard output.

   Kiln ships a reply command for Azure DevOps (below), and none for GitHub. **On GitHub**, to have replies, have your check result command print `Reply-To: <id>` after the heading of each comment on a line, with `<id>` the `id` of the thread's first comment (its `in_reply_to_id` when the comment is itself a reply), since GitHub takes replies only to a thread's first comment; a comment on the pull request and a review's own text have no thread, so print no `Reply-To:` for them. Your reply command finds the pull request of `KILN_COMMIT` (`GET /repos/{owner}/{repo}/commits/{commit}/pulls`), lists every page of its comments on lines (`per_page=100`) and exits 0 when one with `in_reply_to_id` the token, by its own login, holds the whole trailer of this reply, the file's last line, with the 12 hex digits of `KILN_COMMIT`; otherwise it scans the file and posts it with `POST /repos/{owner}/{repo}/pulls/{pull_number}/comments/{id}/replies` and the body `{"body": <the file's text>}`, which needs "Pull requests: write" on the one repo.

   **On Azure DevOps** Kiln ships three commands, `scripts/azure-devops/publish`, `scripts/azure-devops/check-result` and `scripts/azure-devops/reply`, POSIX sh, to name in a repo's settings (the example below). They need `az` signed in with `az login` and its extension added with `az extension add --name azure-devops`, Git credentials for `dev.azure.com` that need no prompt, such as Git Credential Manager, `jq` and, for publishing and replying, `gitleaks`. A missing one fails with its name, and none installs anything. All three take only a copy whose `origin` is `https://[<user>@]dev.azure.com/<org>/<project>/_git/<repo>`, read as written, before any `insteadOf`.

   - The publish command needs a work item number, so give the repo `"work_item": "required"`. It pushes the card's commit, with force, to `<type>/<work item>-<name>`: the type from the title's Conventional Commits prefix (`feat`, `fix`, `chore`, `docs`, `test`, `refactor`, `perf`, `build`, `ci` or `style`, else `chore`) and the name from `card/<id>-<name>`. It opens a draft pull request into `main` with the work item linked, or updates the open one and links the item again. The text is cut to 3900 bytes on a character boundary. It keeps a clone, made once from the copy, under `<data>/azure-devops/<org>/<project>/<repo>`. Before anything leaves the machine it scans the change against `main`, its commit message, the title and the text with `gitleaks stdin`, and a hit pushes nothing; your own rules, such as names to refuse, reach gitleaks as `GITLEAKS_CONFIG` in the core's environment, which the core passes through.
   - The check result command takes one argument, the path of the repo's copy, which fixes the repo in the command. It finds the active pull request whose source is `KILN_COMMIT`, and prints `closed` when there is none and every pull request of the commit was abandoned. It prints `review` for a comment of type `text`, not deleted, in a thread not deleted, or a vote of -5 or -10, at or after `KILN_SINCE`, both cut to the second, with the feedback oldest first before it. The pull request's creator is the signed-in user who published it, and that person's own comments and votes are left out. After the heading of each text comment it prints a line `Reply-To: <thread id>/<comment id>`, the two ids as Azure DevOps gives them, and none for a vote. Otherwise the result is the pull request's blocking build policies for the commit, with the failed tasks' logs before `failed` and, at the end, the error issues that the build's other records (tasks that did not fail, jobs, stages) reported, each cut to 4,000 characters and together to 10,000 bytes, or, for a build with no failed task, its pipeline, its result, who cancelled it, and its errors. A blocking build for the commit with status `queued` and `context.isExpired` true is expired, which Azure DevOps marks once `main` moves; when no build is rejected or still to come and one is expired, it prints `expired`, with each expired build named by its pipeline and old result before it. It only reads, and queues no build. To try it by hand: `KILN_COMMIT=<commit> KILN_SINCE=1970-01-01T00:00:00Z <kiln>/scripts/azure-devops/check-result ~/kiln-live/work.git`.
   - The reply command takes one argument, the path of the repo's copy, since the core tells a reply command no `KILN_REPO`: `"reply_command": "<kiln>/scripts/azure-devops/reply /path/to/copy.git"`. It takes only a token `<thread id>/<comment id>` of two whole numbers from 1, and any other exits 3. It scans the file with `gitleaks stdin --exit-code 9`: a hit exits 3 and says only that gitleaks flagged the reply, and any other failure of gitleaks, a bad `GITLEAKS_CONFIG` included, exits 2 so that the core tries again; the same `GITLEAKS_CONFIG` as for publishing carries your names to refuse. It finds the active pull request of `KILN_COMMIT`; a thread or comment that is missing or deleted, or a comment that is not of type `text`, exits 3, and no active pull request exits 2. It posts nothing and exits 0 when the thread has a comment with `parentCommentId` that comment, by the pull request's creator, that holds the whole trailer. Otherwise it adds one comment to the thread with `parentCommentId` that comment, through `az devops invoke --area git --resource pullRequestThreadComments --http-method POST`, under your own sign-in. It changes no thread status, vote, description or title. To try it by hand, with a token from a `Reply-To:` line: `KILN_COMMIT=<commit> KILN_REPLY_TO=<token> KILN_REPLY_FILE=<file> <kiln>/scripts/azure-devops/reply ~/kiln-live/work.git`.

   The commands run from the checkout of Kiln that the settings name, as it is: Kiln's update does not move that checkout, and one left on another branch runs that branch's commands.

   Instead of `--repo` and the flags of one repo, `--settings <file>`, which takes an absolute path, reads the repos from a settings file: one JSON object whose member `repos` is a list of objects, each with these members.

   - `name`: the repo's name, ASCII letters, digits and `-`, at most 40 characters, unique.
   - `copy`: the absolute path of the repo's bare copy, made as in step 3.
   - `own`: `true` for Kiln's own repo, whose merges update the core; exactly one repo has it.
   - `publish_command`, `check_result_command` and `spec_hosts` (a list of names, or `["*"]`): what `--publish-command`, `--check-result-command` and `--spec-hosts` give, each optional.
   - `reply_command`: the repo's reply command (above); optional, and there is no flag for it: a core started from its flags posts no replies.
   - `limit`: the most cards of the repo in progress at once, ready to merge included; optional, 3 by default, at least 1.
   - `work_item`: `"required"` when the repo's pull requests cannot merge without a linked work item: a card of it whose review passes waits for you until it has a number; optional, none needed by default.
   - `toolchain`: the repo's own toolchain, `{"dockerfile": "<absolute path>", "inputs": ["<path in the repo>", …]}`, with an optional `cache`, `{"dockerfile": "<absolute path>", "inputs": ["<path in the repo>", …], "path": "<absolute path in the run>"}`; optional, and never on Kiln's own repo. Without it the repo's runs use `kiln-run`. See [A repo's own toolchain](#a-repos-own-toolchain).
   - `memory`: the memory of each of the repo's runs, without swap, as `"<n>m"` or `"<n>g"` (MiB or GiB), with `n` a whole number without a leading zero and at least `6m`; optional, `"4g"` by default.
   - `cpus`: the CPUs of each of the repo's runs, a whole number from 1; optional, 2 by default. A run is also pinned to as many CPUs, so that `nproc` inside it shows them: Kiln picks the CPUs least used by the runs on the engine, so that runs side by side get CPUs of their own while there are enough. A run that asks for more CPUs than the engine has (`docker info --format '{{.NCPU}}'`) does not start: its card waits for a run, and the core says why once.

   `memory` and `cpus` apply to the repo's runs only, at every stage, from the next run that starts; the save and the core's build keep 4g and 2 CPUs. A value that is not as above stops the core at its start, with the repo and the reason.

   Beside `repos`, the optional member `limit` at the top of the file is the instance's limit: the most cards of all repos together that are in progress and not yet ready to merge; 3 by default, at least 1. A core started from its flags has 3.

   A member the file does not know is refused, so a misspelt one is not left out silently. This is an example with Kiln's own repo alone, written with `jq` so that no command has to be escaped by hand:

   ```sh
   jq -n --arg copy "$HOME/kiln-live/repo.git" \
         --arg pub "${KILN_PUBLISH_COMMAND-}" --arg check "${KILN_CHECK_RESULT_COMMAND-}" \
         '{repos: [{name: "kiln", copy: $copy, own: true, spec_hosts: ["*"],
                    publish_command: $pub, check_result_command: $check}]}' \
         > ~/kiln-live/settings.json
   chmod 600 ~/kiln-live/settings.json
   ./kiln launch --data <dir> --settings ~/kiln-live/settings.json --model <model id>
   ```

   Kiln's own repo keeps the name `kiln`, which every card of an instance started from flags has: under another name, the open cards of those instances refuse the start. None of `--repo`, `--publish-command`, `--check-result-command` and `--spec-hosts` may be given with `--settings`. Every core reads the file at its start, the new core of an update too, so a change counts from the next restart. A repo taken out of the file while it has cards that are not done or dropped refuses the start, and names them. The file holds the same commands as the variables do, so keep it outside every repo, with mode 0600. `kiln card` takes `--settings` and `--repo <name>`, which must be one of the file's repos and may be left out when there is one.

   The file may hold more than one repo. Each repo's publish command and check result command are run for that repo's cards only, with `KILN_REPO` the copy of the card's repo, and each card is published from, tested against and closed by its own repo's `main`. A repo without a publish command publishes none of its cards: a review of one of them that passes waits for you. Only a merge in Kiln's own repo updates the core. To add a second repo, make its copy as in step 3, whose `HEAD` must be `main`:

   ```sh
   git clone --bare <work repo> ~/kiln-live/work.git
   ```

   Then write the file with both repos. This example writes it beside the old one and renames it over it:

   ```sh
   jq -n --arg copy "$HOME/kiln-live/repo.git" \
         --arg pub "${KILN_PUBLISH_COMMAND-}" --arg check "${KILN_CHECK_RESULT_COMMAND-}" \
         --arg work "$HOME/kiln-live/work.git" \
         --arg workpub "$KILN_SOURCE/scripts/azure-devops/publish" \
         --arg workcheck "$KILN_SOURCE/scripts/azure-devops/check-result $HOME/kiln-live/work.git" \
         --arg workreply "$KILN_SOURCE/scripts/azure-devops/reply $HOME/kiln-live/work.git" \
         '{limit: 3,
           repos: [{name: "kiln", copy: $copy, own: true, spec_hosts: ["*"],
                    publish_command: $pub, check_result_command: $check},
                   {name: "work", copy: $work, limit: 1, work_item: "required",
                    publish_command: $workpub, check_result_command: $workcheck,
                    reply_command: $workreply}]}' \
         > ~/kiln-live/settings.json.new
   chmod 600 ~/kiln-live/settings.json.new && mv ~/kiln-live/settings.json.new ~/kiln-live/settings.json
   ```

   Here the `work` repo is on Azure DevOps and uses the shipped commands (above), with `KILN_SOURCE` the checkout of Kiln. Each command is run with `sh -c`, so a path with a space in it is quoted inside the string, for example `"'$KILN_SOURCE/scripts/azure-devops/publish'"`.

   The file is read again at the next start: stop the launcher with Ctrl-C and run `KILN_SETTINGS=~/kiln-live/settings.json scripts/kiln-up`. An update while Kiln runs reads the file too, and a file it refuses then ends the launcher, so change the file with Kiln stopped, or write it beside the old one and rename it over it, as the example does.

5. Open the screen at <http://127.0.0.1:4747/>. The core prints the address when it starts, and `--listen` serves the screen on another loopback address. Cards are written on the screen, or with `./kiln card --data <dir> [--settings <file>] [--repo <name>] <text>`. A card can name earlier cards as predecessors; it is queued until they are done, and then its spec run starts by itself. A card is also queued while its repo has as many cards in progress as its limit, or the instance as many cards in progress that are not yet ready to merge as the instance's limit, and starts by itself once a place frees; its page says which limit it waits for, and the line above the columns shows the counts. A card can also name one merged card that it fixes; the screen counts the merged cards that needed a follow-up fix. `./kiln run` carries out one run by hand, through the proxy that a core keeps and gives the credential. `--page <file>` reads the page from that file on every request instead of the embedded one, so that a change to it shows after a refresh; it is for work on the screen, and the file is trusted like the program itself. A page left open while the core is restarted with another page reloads itself once; with `--page` it reloads when the file changes.

## A repo's own toolchain

A repo other than Kiln's own can bring its own toolchain: the tools its build and tests need, and the package caches they need offline, which belong in a cache (below). Its `toolchain` member in the settings file has two members, and an optional third, `cache`.

- `dockerfile`: the absolute path of a Dockerfile kept in the instance, beside the settings file, never in a repo. The image is built with the repo's `main`'s head as its context, `git archive` of it, with this Dockerfile added as `Dockerfile.kiln-toolchain`, a path `main` may not hold. `COPY` paths are therefore paths in the repo, and the repo's `.dockerignore` applies.
- `inputs`: the files and directories of the repo whose change makes the image due again, such as its lock files; optional. A path is relative to the repo's root, in clean form. The Dockerfile itself always counts.

A repo with a toolchain has a name of lower-case letters, digits and `-` that ends in a letter or digit. The core builds two images for it: `kiln-toolchain-<repo>` from the Dockerfile, and `kiln-run-<repo>`, Kiln's layer of the running core on top of it. Every run of the repo uses `kiln-run-<repo>`. They are built, with the network, when a run of the repo is about to start and they are missing, or when the Dockerfile, an input at `main` or Kiln's layer changed since. The repo's runs wait while the build runs or after it failed, and other repos' runs go on. The core prints the build's start and end, and a failure once, with the end of the build's output. A failed build is tried again at once when the Dockerfile, an input or Kiln's layer changes, and otherwise a minute after the failure. Kiln never removes these images; a rebuild leaves the previous one untagged.

The Dockerfile must leave or provide:

- uid 1000 free, for the run's user;
- `sh`, `curl`, `sha256sum`, `useradd`, `install`, `mkdir` and `id`, for Kiln's layer;
- `git`, `find` and `chmod`, for the save;
- a glibc system, since Kiln's layer installs Claude Code's `linux-x64` or `linux-arm64` build, not its `-musl` one.

A run is uid 1000 and the build is root, so whatever the Dockerfile installs that a run reads must be readable by any user, and a cache a tool writes into while it runs must also be writable by uid 1000. Pin the base image by its digest: a newer base under the same tag does not make the image due. Add a toolchain to a repo while none of its implement runs is in flight, since such a run's save would wait for `kiln-run-<repo>`, which only a start builds.

### A repo's package caches

The packages a build restores change with every lock file, so they are kept out of the toolchain image, in a volume of their own that every run of the repo mounts read-only. `cache` has three members:

- `dockerfile`: the absolute path of the cache's Dockerfile, kept in the instance like the toolchain's. It is built with `main`'s head as the context, as `Dockerfile.kiln-cache`, a path `main` may not hold, into `kiln-cache-<repo>`. It starts with `ARG TOOLCHAIN` and `FROM ${TOOLCHAIN}`, which is the repo's toolchain image, and `COPY`s only the lock files and props the restore needs.
- `inputs`: those lock files and props, whose change makes the cache due again; optional. The Dockerfile, `path` and the toolchain image always count, Kiln's layer does not.
- `path`: where the runs see the cache, an absolute path such as `/opt/cache`. It is in clean form, of ASCII letters, digits, `.`, `_` and `-`, and it is not `/`, and neither is, is inside nor holds `/work`, `/kiln`, `/home`, `/tmp`, `/proc`, `/sys`, `/dev`, `/etc`, `/run`, `/usr`, `/bin`, `/sbin`, `/lib` or `/lib64`.

The Dockerfile's `CMD` does the restore into `path`, and then makes it readable by any user. It runs in the container `kiln-fill-<repo>` from `kiln-cache-<repo>`, with the network and the repo's `memory` and `cpus`, as the image's user, with the volume `kiln-cache-<repo>-<digest>` mounted read-write at `path`. For example:

```dockerfile
ARG TOOLCHAIN
FROM ${TOOLCHAIN}
WORKDIR /src
COPY package.json package-lock.json NuGet.config Directory.Packages.props ./
COPY src/App/App.csproj src/App/
CMD ["sh", "-c", "set -eu; npm ci --cache /opt/cache/npm --ignore-scripts && dotnet restore --packages /opt/cache/nuget && chmod -R a+rX /opt/cache"]
```

A restore in a `RUN` instruction at `path` lands in the volume too, by the engine's copy of the image's content into a new volume, but outside the repo's memory and CPUs. The volume's top directory takes the owner and mode of `path` in the image, so a fill that is not root needs `RUN install -d -o <user> <path>`.

The runs see the cache read-only, as uid 1000. Point the tools at it there: npm with `npm ci --offline --cache /opt/cache/npm`, and NuGet as a fallback folder, `fallbackPackageFolders`, with the restore going into the run's own tree, since NuGet would write into its global packages folder. A tool that writes into its cache while it runs fails on it. The toolchain Dockerfile then holds tools only, so a lock file's change fills the cache again instead of rebuilding the toolchain.

Each run of the repo is told the cache's path, that it is read-only and filled from `main`, and to install the packages from it offline, into `/tmp`.

The core builds `kiln-cache-<repo>` and fills the volume after the toolchain's images, beside the tick, when a run of the repo is about to start and the volume of this moment is not filled. The core prints the fill's start and end. A volume counts as filled only once its fill has exited 0: `kiln-fill-<repo>` is kept as that proof, and a volume left by a killed or failed fill is removed and filled again. The repo's runs wait while the fill runs or after it failed, and other repos' runs go on. A failure is printed once, with the end of the fill's output, and tried again at once when the cache's Dockerfile, its inputs or the toolchain change, and otherwise a minute after the failure; `docker logs kiln-fill-<repo>` shows the whole output. A run in flight keeps the volume it started with.

After each fill of a repo's cache, and once at the core's start, the core removes the repo's old cache volumes. These are the ones `docker volume ls --filter label=kiln.cache=<repo>` lists whose digest is not the one of this moment, and that no container uses: `docker ps --all --filter volume=<name>` names none. It removes each by name with `docker volume rm`, without force. A volume that a run in flight or a stopped container still uses stays until the first fill or start after that container is gone, so the engine holds the current volume and those that containers used at the last pass. A removal that fails is printed once and tried again on the next pass; it holds no run. A volume without the label, the fill container `kiln-fill-<repo>` and the image `kiln-cache-<repo>` are never removed. Neither are the volumes of a repo taken out of the settings or whose cache was taken out.

For example, with the `work` repo of the example above:

```sh
jq -n --arg copy "$HOME/kiln-live/repo.git" --arg work "$HOME/kiln-live/work.git" \
      --arg dockerfile "$HOME/kiln-live/work.Dockerfile" --arg cache "$HOME/kiln-live/work-cache.Dockerfile" \
      '{repos: [{name: "kiln", copy: $copy, own: true},
                {name: "work", copy: $work,
                 toolchain: {dockerfile: $dockerfile,
                             cache: {dockerfile: $cache, inputs: ["package-lock.json", "nuget"], path: "/opt/cache"}}}]}' \
      > ~/kiln-live/settings.json.new
chmod 600 ~/kiln-live/settings.json.new && mv ~/kiln-live/settings.json.new ~/kiln-live/settings.json
```

## Where the decisions are

- [CONTEXT.md](CONTEXT.md): Kiln's words, and the words to avoid.
- [docs/adr/](docs/adr/): the decisions, one file each.
- [docs/settled.md](docs/settled.md): what cards have settled under each decision.
- [docs/open-points.md](docs/open-points.md): what the decisions do not settle yet, listed by the card that has to.
- [docs/phases.md](docs/phases.md): the POC and MVP lists.
- [docs/dependencies.md](docs/dependencies.md): every direct dependency, and why it was chosen.
- [CLAUDE.md](CLAUDE.md): the rules for all work in this repo.
