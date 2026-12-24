#!/usr/bin/env python3
"""How often does a judge model get the suite's llm graders right?

lib/judge-samples holds outputs with known answers: files real runs left
(`evals/run.sh review-health`, and design-plan), and copies edited to break one
thing each. samples.json holds each copy as its edits, with the verdict each
grader should give. This asks the judge the same questions grade.py asks, the
same way, and counts the wrong answers.

  judge_score.py [--one-word] [--votes N] <model>...   ask each model; costs money
  judge_score.py --regex                               the free graders only

--one-word asks in the CLI's own wording, one word and no reason, which is how
`claude plugin eval` will ask the same model.

Exit codes: 0 every verdict right, 1 some wrong, 2 the harness broke.
"""
import concurrent.futures
import json
import os
import sys
import tempfile

import grade

LIB = os.path.dirname(os.path.abspath(__file__))
SAMPLES = os.path.join(LIB, "judge-samples")
# More than a graded case uses: this asks a hundred-odd questions, not a dozen.
WORKERS = 8


class Sample:
    """Stands in for grade.Run: one text, whatever path the grader names."""

    def __init__(self, entry, source):
        self.name = entry["name"]
        self.case = source["case"]
        self.focus = source["focus"]
        self.expect = entry["expect"]
        self.text = open(os.path.join(SAMPLES, entry["file"]), encoding="utf-8").read()
        for e in entry.get("edits", []):
            # An edit that no longer applies would leave a good output
            # labelled as a broken one.
            if self.text.count(e["replace"]) != 1:
                grade.die(f"samples.json: {self.name}: the text to replace is in {entry['file']} "
                          f"{self.text.count(e['replace'])} times, not once: {e['replace'][:80]!r} — "
                          "update that edit to match the file, then check with judge_score.py --regex")
            self.text = self.text.replace(e["replace"], e["with"])

    def focus_text(self, focus, judged=False):
        path = focus.get("path") if isinstance(focus, dict) else focus
        if path != self.focus:
            grade.die(f"samples.json: {self.name} stands in for {self.focus}, but its grader reads {path} "
                      "— fix the file's focus there, or drop that grader from the sample's expect")
        return self.text, None


def questions(kind):
    """(sample, grader, expected) for every known answer about a `kind` grader."""
    doc = json.load(open(os.path.join(SAMPLES, "samples.json"), encoding="utf-8"))
    out, graders = [], {}
    for entry in doc["samples"]:
        s = Sample(entry, doc["files"][entry["file"]])
        if s.case not in graders:
            case = grade.parse_case(os.path.join(os.path.dirname(LIB), s.case, "case.yaml"))
            graders[s.case] = {g["name"]: g for g in case["graders"]}
        for name, want in s.expect.items():
            if name not in graders[s.case]:
                grade.die(f"samples.json: {s.name} expects a verdict from {name}, which "
                          f"{s.case}/case.yaml doesn't have — rename it there or here")
            if want not in ("PASS", "FAIL"):
                grade.die(f"samples.json: {s.name}: {name} must be PASS or FAIL, not {want!r}")
            if graders[s.case][name]["type"] == kind:
                out.append((s, graders[s.case][name], want == "PASS"))
    return out


def word(passed):
    return "PASS" if passed else "FAIL"


def score_regex():
    wrong = 0
    asked = questions("regex")
    for s, g, want in asked:
        got, detail = grade.grade_regex(g, s)
        if got != want:
            wrong += 1
            print(f"  WRONG  {s.name}  {g['name']}: said {word(got)}, should be {word(want)} ({detail})")
    print(f"regex: {len(asked) - wrong} of {len(asked)} verdicts right")
    return wrong


def score_model(model, one_word, n):
    asked = questions("llm")
    wrong = votes_wrong = 0
    cost = 0.0
    with tempfile.TemporaryDirectory() as cwd, \
            concurrent.futures.ThreadPoolExecutor(WORKERS) as pool:
        futures = []
        for s, g, want in asked:
            prompt, _ = grade.judge_prompt(g, s, one_word)
            futures.append([pool.submit(grade.vote, prompt, model, cwd, one_word) for _ in range(n)])
        for (s, g, want), futs in zip(asked, futures):
            votes = [f.result() for f in futs]
            bad = next((v["error"] for v in votes if v["error"]), None)
            if bad:
                pool.shutdown(cancel_futures=True)
                grade.die(f"{model}: {s.name} {g['name']}: {bad} — if it's a usage limit or an outage, "
                          "rerun once that clears; if the judge gave no verdict, score another model")
            cost += sum(v["cost"] for v in votes)
            missed = [v for v in votes if v["passed"] != want]
            votes_wrong += len(missed)
            got = grade.majority(votes)
            if got != want:
                wrong += 1
            if missed:
                print(f"  {'WRONG' if got != want else 'split'}  {s.name}  {g['name']}: should be "
                      f"{word(want)}, votes {' '.join(word(v['passed']) for v in votes)}")
                if missed[0]["reason"]:
                    print(f"         {' '.join(missed[0]['reason'].split())[:grade.REASON_HEAD]}")
    print(f"{model}{', one word' if one_word else ''}: {len(asked) - wrong} of {len(asked)} verdicts "
          f"right, {len(asked) * n - votes_wrong} of {len(asked) * n} votes, ${cost:.2f}", flush=True)
    return wrong


def main():
    args, models, one_word, votes = sys.argv[1:], [], False, grade.JUDGE_VOTES
    if args == ["--regex"]:
        sys.exit(1 if score_regex() else 0)
    while args:
        a = args.pop(0)
        if a == "--one-word":
            one_word = True
        elif a == "--votes" and args and args[0].isdigit() and int(args[0]) % 2:
            votes = int(args.pop(0))
        elif a.startswith("-"):
            grade.die("usage: judge_score.py [--one-word] [--votes <odd number>] <model>... | --regex")
        else:
            models.append(a)
    if not models:
        grade.die("name a judge model to score, like haiku or sonnet, or pass --regex for the free graders")
    sys.exit(1 if sum([score_model(m, one_word, votes) for m in models]) else 0)


if __name__ == "__main__":
    main()
