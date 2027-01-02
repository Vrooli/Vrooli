# Read go test -json with jq -s. Supply the package followed by exact test names.
# Use --argjson reject_any_skip true when the suite permits no skipped tests.
. as $events
| $ARGS.positional as [$package, $test]
| if $package == null or $test == null then error("expected a package and at least one test") else . end
| [
    $ARGS.positional[1:][] as $name
    | [$events[] | select(.Package == $package and .Test == $name)
        | .Action | select(. == "pass" or . == "fail" or . == "skip")] as $outcomes
    | {
        test: ($package + "/" + $name),
        outcome: (if $outcomes == [] then "missing"
                  elif all($outcomes[]; . == "pass") then "pass"
                  elif any($outcomes[]; . == "fail") then "fail"
                  else "skip" end)
      }
  ] as $required
| ($events | any(.Package == $package and .Test == null and .Action == "pass")) as $package_passed
| ($required[] | "\(.outcome) \(.test)"),
  (if $package_passed then empty else "missing package pass ($package)" end),
  (if ($package_passed | not) or any($events[]; .Action == "fail") or any($required[]; .outcome != "pass")
      or ($ARGS.named.reject_any_skip == true and any($events[]; .Action == "skip"))
   then error("Go test evidence did not satisfy the gate")
   else empty end)
