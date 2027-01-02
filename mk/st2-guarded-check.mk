# Shared pre/post SW23 guard around the supported make check target.
# Including Makefiles set ST2_REPO_ROOT and ST2_CHECK_TARGETS before this include.
.PHONY: check check-unwrapped
check:
	@set +e; \
	before="$$(git -C "$(ST2_REPO_ROOT)" rev-parse HEAD)"; \
	echo "ST2_CHECK_BASE_REVISION=$$before"; \
	VROOLI_REPO_ROOT="$(ST2_REPO_ROOT)" ST2_BASE_REVISION="$$before" bash "$(ST2_REPO_ROOT)/scenarios/research-desk/scripts/st2-guarded-landing.sh" pre; pre=$$?; \
	if [ $$pre -ne 0 ]; then echo "ST2_SHARED_CHECK_RESULT pre=$$pre inner=not_run post=not_run"; exit $$pre; fi; \
	$(MAKE) check-unwrapped; inner=$$?; \
	VROOLI_REPO_ROOT="$(ST2_REPO_ROOT)" ST2_BASE_REVISION="$$before" bash "$(ST2_REPO_ROOT)/scenarios/research-desk/scripts/st2-guarded-landing.sh" post; post=$$?; \
	echo "ST2_SHARED_CHECK_RESULT pre=$$pre inner=$$inner post=$$post"; \
	if [ $$inner -ne 0 ]; then exit $$inner; fi; exit $$post

check-unwrapped: $(ST2_CHECK_TARGETS)
