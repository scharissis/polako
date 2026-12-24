"""The eval suite's half of a publish PR (.github/workflows/evals.yml).

A release that changes a skill runs that skill's cases on the tag before the
publish PR merges, and this writes what they found into the PR's body. Two
commands, both read-only over the checkout and the results tree:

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

Python because run.sh and grade.py already need it and jq isn't required.
cmd/polako/evalspublish_test.go runs both commands against a fake tree.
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
        out += ["", "Failed graders. A judge split can flip one, so read the run before you trust it:", ""]
        out += [f"- {f}" for f in failing]
    return "\n".join(out)


def main():
    a = sys.argv[1:]
    if len(a) >= 2 and a[0] == "cases":
        for name in cases(a[1], set(a[2:])):
            print(name)
    elif len(a) >= 4 and a[0] == "report":
        print(report(a[1], a[2], a[3], a[4:]))
    else:
        sys.exit("usage: publish.py cases <evals dir> <skill>... | "
                 "report <results dir> <tag> <run url> <case>...")


if __name__ == "__main__":
    main()
