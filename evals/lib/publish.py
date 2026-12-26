"""The eval suite's half of a publish PR (.github/workflows/evals.yml).

A release that changes a skill runs that skill's cases on the tag before the
publish PR merges, and this writes what they found into the PR's body. Three
commands, all read-only over the checkout and the results tree:

  publish.py cases <evals dir> <skill>...
      One case name per line: every case.yaml whose prompt invokes one of the
      skills, in name order. by-hand.yaml cases are left out on purpose: they
      fetch Playwright and a Chromium, and evals/README.md keeps them to
      run.sh by hand.

  publish.py report <results dir> <tag> <run url> <case>...
      The markdown section for the PR body, from what run.sh left behind:
      each case's verdict file, summary.json and run stream. A case named here
      with no directory under results was never run, which is the --max-cost
      cap stopping the suite.

  publish.py keep <results dir> <dest dir>
      Copies what explains each case that isn't green into dest, for the
      workflow to upload: the transcript, evidence.md, the judge's prompts and
      replies. On a public repo anyone signed in to GitHub can download an
      artifact, and GitHub masks secrets in logs only, so tokens are blanked
      here and the account's rate-limit events are left out.

Python because run.sh and grade.py already need it and jq isn't required.
cmd/polako/evalspublish_test.go runs all three against a fake tree.
"""

import json
import os
import re
import sys

PROMPT = re.compile(r"^\s*prompt:\s*/polako:([a-z0-9-]+)", re.M)

# run.sh's verdict file, as words a reader takes in at a glance.
SAYS = {
    "GREEN": "green",
    "RED": "**red**",
    "TIMED-OUT": "**red**, timed out",
    "HARNESS-ERROR": "harness error, not a skill verdict",
    "NEEDS-HUMAN": "needs a human to grade",
}

# What a red case is read from. The workspace stays behind: evidence.md quotes
# the files that matter in it.
KEEP = ("verdict", "summary.json", "evidence.md", "run.stream.jsonl", "run.err")

# The two Claude credentials, GitHub's tokens, and the basic auth header
# actions/checkout writes into git config. grade.py holds the same line, and
# blanks them before it cuts anything short; this covers the files it only
# copies from.
TOKENS = re.compile(r"sk-ant-[\w-]+|gh[a-z]_[\w.-]+|github_pat_\w+|(?<=basic )[A-Za-z0-9+/=]{16,}", re.I)


def cases(evals_dir, skills):
    out = []
    for name in sorted(os.listdir(evals_dir)):
        path = os.path.join(evals_dir, name, "case.yaml")
        try:
            text = open(path).read()
        except OSError:
            continue
        m = PROMPT.search(text)
        if m and m.group(1) in skills:
            out.append(name)
    return out


def cost(case_out):
    total = 0.0
    try:
        lines = open(os.path.join(case_out, "run.stream.jsonl")).read().splitlines()
    except OSError:
        lines = []
    for line in lines:
        try:
            ev = json.loads(line)
        except ValueError:
            continue
        if ev.get("type") == "result" and isinstance(ev.get("total_cost_usd"), (int, float)):
            total += ev["total_cost_usd"]
    try:
        total += json.load(open(os.path.join(case_out, "summary.json"))).get("judge_cost_usd", 0)
    except (OSError, ValueError):
        pass
    return total


def scrub(path):
    out = []
    for line in open(path, encoding="utf-8", errors="replace"):
        try:
            ev = json.loads(line)
        except ValueError:
            ev = None
        if isinstance(ev, dict) and ev.get("type") == "rate_limit_event":
            continue
        out.append(TOKENS.sub("[redacted]", line))
    return "".join(out)


def keep(results, dest):
    kept, size = [], 0
    for name in sorted(os.listdir(results)):
        case_out = os.path.join(results, name)
        if not os.path.isdir(case_out):
            continue
        try:
            if open(os.path.join(case_out, "verdict")).read().strip() == "GREEN":
                continue
        except OSError:
            pass
        judge = os.path.join(case_out, "judge")
        files = list(KEEP) + [os.path.join("judge", f) for f in
                              (sorted(os.listdir(judge)) if os.path.isdir(judge) else [])]
        for f in files:
            src = os.path.join(case_out, f)
            if not os.path.isfile(src):
                continue
            body = scrub(src)
            to = os.path.join(dest, name, f)
            os.makedirs(os.path.dirname(to), exist_ok=True)
            open(to, "w", encoding="utf-8").write(body)
            size += len(body.encode("utf-8"))
        kept.append(name)
    return f"kept {size / 1e6:.1f} MB of transcripts, before compression, for: {', '.join(kept) or 'no case'}"


def row(*cells):
    return "| " + " | ".join(cells) + " |"


def report(results, tag, run_url, names):
    rows, failing = [], []
    green = ran = 0
    spent = 0.0
    for name in names:
        case_out = os.path.join(results, name)
        if not os.path.isdir(case_out):
            rows.append(row(f"`{name}`", "not run, the spend cap stopped the suite", "", ""))
            continue
        ran += 1
        try:
            verdict = open(os.path.join(case_out, "verdict")).read().strip()
        except OSError:
            verdict = "HARNESS-ERROR"
        if verdict == "GREEN":
            green += 1
        graders = ""
        try:
            summary = json.load(open(os.path.join(case_out, "summary.json")))
            vs = summary.get("verdicts") or []
            passed = sum(1 for v in vs if v.get("verdict") == "pass")
            graders = f"{passed}/{len(vs)}"
            bad = [v["name"] for v in vs if v.get("verdict") == "FAIL"]
            if bad:
                failing.append(f"`{name}`: " + ", ".join(f"`{b}`" for b in bad))
        except (OSError, ValueError, KeyError):
            pass
        c = cost(case_out)
        spent += c
        rows.append(row(f"`{name}`", SAYS.get(verdict, verdict), graders, f"${c:.2f}"))

    out = [
        f"**Evals on {tag}:** {green} of {len(names)} cases green, ${spent:.2f} "
        f"([run]({run_url})).",
        "",
        row("Case", "Verdict", "Graders passed", "Cost"),
        row("---", "---", "---", "---"),
        *rows,
    ]
    if failing:
        out += ["", "Failed graders. A judge split can flip one, so read its transcript before you trust it. The run's page has it as an artifact for 30 days:", ""]
        out += [f"- {f}" for f in failing]
    return "\n".join(out)


def main():
    a = sys.argv[1:]
    if len(a) >= 2 and a[0] == "cases":
        for name in cases(a[1], set(a[2:])):
            print(name)
    elif len(a) >= 4 and a[0] == "report":
        print(report(a[1], a[2], a[3], a[4:]))
    elif len(a) == 3 and a[0] == "keep":
        print(keep(a[1], a[2]))
    else:
        sys.exit("usage: publish.py cases <evals dir> <skill>... | "
                 "report <results dir> <tag> <run url> <case>... | "
                 "keep <results dir> <dest dir>")


if __name__ == "__main__":
    main()
