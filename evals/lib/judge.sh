# shellcheck shell=bash
# The model that judges the suite's llm graders, sourced by run.sh and
# plugin-eval.sh so both ask the same one. A tier alias, never an id: a
# versioned id is a default that rots.
#
# It's the cheapest model that gets every sample in lib/judge-samples right.
# Measure again with lib/judge_score.py before changing it.
# shellcheck disable=SC2034 # read by the scripts that source this file
judge_model=haiku
