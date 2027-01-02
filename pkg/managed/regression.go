package managed

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/pkg/agentjson"
	"github.com/yintamaa/life-agent/pkg/evidence"
	"github.com/yintamaa/life-agent/pkg/regression"
)

// Delivery adapters can represent non-local or stateful tests and must
// never be replayed automatically. Reports and unrelated refactors keep
// their existing workflow.
var bug = regexp.MustCompile(`(?i)修复|修正|解决.{0,15}(?:缺陷|错误|异常|漏判)|回归(?:测试|用例|断言)|\b(?:bug|fix(?:es|ing|ed)?|regression)\b`)
var issue = regexp.MustCompile(`(?i)(?:#|(?:issue|ticket)[ \t]+|/issues/)[0-9]+(?:\b|$)`)
var symptom = regexp.MustCompile(`(?i)报错|崩溃|失败|错误|异常|丢失|漏判|不生效|无法|不符合预期|\b(?:[a-z]*error|[a-z]*exception|panic|crash(?:es)?|fail(?:s|ed|ure)?|broken|incorrect|unexpected|wrong|missing)\b`)
var requestTests = regexp.MustCompile(`(?im)(?:^|[，,。;；！!.])[ \t]*(?:(?:请|并|还要|需要)?(?:补充?|补上|新增|增加|添加|更新|编写|提供|交付)(?:项目(?:内|中)?的?)?回归(?:测试|用例|断言)|(?:please )?(?:add|write|include|provide|update) (?:a )?regression tests?\b)`)
var platformTest = regexp.MustCompile(`(?i)提测|测试平台|平台测试|平台回执|测试单号|触发流水线|远程(?:运行|执行|测试)|\b(?:remote|submit|deploy|pipeline|ci|webhook)\b`)
var testsOnly = regexp.MustCompile(`(?im)(?:^|[，,。;；！!])[ \t]*(?:(?:请|本次|此次)?(?:只|仅)(?:允许|需|能)?(?:增加|添加|补充?|扩充|更新|修改|交付|完善)(?:项目|单元|回归)*(?:测试文件|测试用例|测试|用例)(?:[\s，,。；;、！!]|$)|(?:tests?[- ]only|only (?:add|change|update) (?:unit )?tests?)\b)`)

var (
	falsePredicate = regexp.MustCompile(`(?i)\b([a-z_][a-z0-9_.]*)[ \t]*(?:返回|为)[ \t]*(?:false\b|假)`)
	falseReport    = regexp.MustCompile(`(?i)(?:返回|为)[ \t]*(?:false\b|假)[ \t]*时(?:正常|应)?(?:报告|显示)[ \t]*([a-z_][a-z0-9_.]*)[ \t]*未通过`)
)

// A negative example may explicitly require a named predicate to reject
// an input. This only describes that predicate, never the runner's verdict.
func expectedRejection(criterion, line string) string {
	match := falsePredicate.FindStringSubmatch(criterion)
	if match == nil {
		return line
	}
	return falseReport.ReplaceAllStringFunc(line, func(clause string) string {
		if falseReport.FindStringSubmatch(clause)[1] == match[1] {
			return strings.TrimSuffix(clause, "未通过") + "按预期拒绝"
		}
		return clause
	})
}

var (
	skipScenario   = regexp.MustCompile(`(?i)(?:发生|调用|触发|遇到|模拟|预期|保留|抛出|产生|执行).{0,16}(?:跳过|\bskip(?:ped)?\b)|\bpytest\.skip\b`)
	nestedSkip     = regexp.MustCompile(`(?i)(内层|嵌套|子进程|inner (?:test|suite))([^。；;\n]{0,28}?\b[1-9][0-9]* passed[、,， ]+)([1-9][0-9]*) skipped\b`)
	assertedCounts = regexp.MustCompile(`(?i)断言[ \t]*(?:[1-9][0-9]* skipped[、,， ]+[1-9][0-9]* passed|[1-9][0-9]* passed[、,， ]+[1-9][0-9]* skipped)\b`)
	// pytester reports a nested run via assert_outcomes keyword arguments.
	// Counts outside an assertion must still contradict a blanket pass.
	assertedArgs  = regexp.MustCompile(`(?i)(?:断言[ \t]*|\bassert_outcomes\([ \t]*)(?:skipped\s*=\s*[1-9][0-9]*\s*[,，、]\s*passed\s*=\s*[1-9][0-9]*|passed\s*=\s*[1-9][0-9]*\s*[,，、]\s*skipped\s*=\s*[1-9][0-9]*)\b`)
	skipType      = regexp.MustCompile(`(?:捕获|包含|抛出|继承|except|raise|pytest\.)[ \t]*Skipped\b|\bSkipped[ \t]*(?:属于|继承自|是子类)`)
	skipSubject   = regexp.MustCompile(`(?i)其中[ \t]*skipped[ \t]*调用[ \t]*pytest\.skip\b`)
	skipParameter = regexp.MustCompile(`(?i)\b(?:test_[a-z0-9_]+\[[a-z_-]*\bskipped\b[a-z_-]*\]|fixture:skipped\b)`)
	skipMessage   = regexp.MustCompile(`(?i)((?:保留|显示|断言|核对)[ \t]*[a-z_][a-z_ -]{0,50} )skipped([ \t]*(?:的)?(?:跳过原因|消息|提示|信息))`)
	// A pytest.skip call can be followed by the asserted reason in
	// plain text. Require both the inner call and the literal assertion.
	assertedReason = regexp.MustCompile(`(?i)(\bpytest\.skip\b[ \t，,：:]+断言(?:确认)?(?:保留|显示)[ \t]+[a-z_][a-z_-]{0,48} )skipped([ \t]*(?:的)?原因)`)
	// A literal diagnostic checked by a nested test can itself end in
	// "skipped". Leave the surrounding assertions and findings intact.
	skipDiagnostic = regexp.MustCompile(`(?i)((?:要求|断言|预期)[^。；;\n]{0,30}跳过[^。；;\n]{0,30}(?:匹配|比对|原因)[ \t]*[a-z_][a-z_-]{0,48} )skipped\b`)
	unreproduced   = regexp.MustCompile(`(?i)(?:未|没(?:有)?|无法|不能)(?:能|实际|成功)?(?:复现|重现|确认|证明|执行|运行)|证据不足|无关(?:失败|错误)|\b(?:unrelated failure|not (?:reproduced|confirmed|run)|inconclusive|could not reproduce)\b`)
	reviewScope    = regexp.MustCompile(`本(?:节点|次|轮|人|复核)|只读(?:代码|审查|复核|节点分工)|按(?:分工|职责|复核节点限制)|静态(?:核对|复核|检查|分析|审查|推演)|(?:代码|实现)推演|由(?:系统独立|独立|专门)步骤核验|(?i)\b(?:I|read.only reviewer)\b`)
	// The reviewer may describe their own method, never excuse an actual
	// runner omission. Require a first-person subject or a separate clause.
	noRerun        = regexp.MustCompile(`(?:^|[，,（(；;：:]|本人|本次|本轮|本节点|按分工|职责|只读复核|(?:只读|节点|复核){1,3}(?:分工|要求|约束|限制))[ \t]*未(?:实际|再|另行|重复|自行)?(?:执行|运行|重跑)(?:测试|代码|单测)?(?:[，,）)；;：:]|$)|(?i)\b(?:I|read.only reviewer) did not (?:re)?run (?:the )?tests\b`)
	runnerOmission = regexp.MustCompile(`(?:候选|外层|执行节点|运行器|项目测试|测试记录|实际用例|本版|测试套件)[^。；;\n]{0,40}未(?:实际|再|另行|重复|自行)?(?:执行|运行|重跑)`)
	oldFailure     = regexp.MustCompile(`(?i)(旧(?:版|代码|实现)|基线|原实现|\b(?:old|baseline)\b)([^。；，,;\n]{0,120}?)(测试失败|用例失败|\b(?:setup|teardown)\b[ \t]*尚未执行|\b(?:tests? failed|[1-9][0-9]* failed)\b)`)
	currentFinding = regexp.MustCompile(`(?i)候选|交付|新版|新实现|当前|更新后|修复后|仍|还是|依然|但|而|复核|\b(?:new|current|candidate|still|but)\b`)
)

var (
	unittestSummary = regexp.MustCompile(`\bRan ([1-9][0-9]*) tests? in [0-9]+(?:\.[0-9]+)?s[ \t,，。;；]+OK \(skipped=([1-9][0-9]*)\)`)
	allMustRun      = regexp.MustCompile(`(?i)(?:不得|禁止|不能|不可|不允许|不要)跳过(?:任何|任一|任意)(?:一项|一个)?(?:用例|测试)|\bno (?:skipped tests|skips)\b`)
	requiredSkipped = regexp.MustCompile(`(?:新增|关键|必测|指定|目标|本项)(?:的)?(?:回归|测试|用例|场景|断言){1,3}(?:因[^，。；;\n]{1,24}?而|被|已|仍|实际)?跳过|(?:回归测试|回归用例)被跳过`)
)

// An assertion can check that setup aborts before the inner test body.
// Keep the assertion and every other finding. The original receipt is
// never rewritten, including when rechecking it at acceptance.
var (
	noException    = regexp.MustCompile(`(?:不(?:能|得|应|该|可|允许|应该|可以)|禁止|避免|没有|并未|未)[ \t]*$`)
	setupException = regexp.MustCompile(`(?:抛出?|触发|模拟|发生)(?:普通|指定|预期)?(?:异常|错误|[ \t]*[A-Za-z]+Error\b)[ \t]*(?:时|后|的场景)`)
	assertedAbort  = regexp.MustCompile(`(?i)((?:用例|断言|测试)(?:也|已|均)?通过[，,][ \t]*(?:验证|断言|确认)[ \t]*` +
		`(?:setup|初始化|前置钩子)[ \t]*(?:阶段|完成后)?[ \t]*抛出[ \t]*` +
		`(?:异常|错误|[a-z]+(?:error|exception)(?:\([^。\n)]{0,60}\))?)[ \t]*时` +
		`(?:(?:保留|保持)[^，,。；;\n()但却应须需]{1,48}(?:\([^。；;\n)]{0,48}\))?)?[，,][ \t]*` +
		`(?:内层)?测试体)(?:未|没有)(?:执行|运行)([。；;]|$)`)
)

func expectedSetupResult(criterion, line string) string {
	if !strings.Contains(line, "测试体") || strings.Contains(criterion, "测试体") {
		return line
	}
	at := setupException.FindStringIndex(criterion)
	if at == nil || noException.MatchString(criterion[:at[0]]) {
		return line
	}
	return assertedAbort.ReplaceAllString(line, "${1}未进入$2")
}

// A named, green unittest suite can contain tests for other platforms.
// Ignore only its matching runner footer for contradiction detection.
// The original report, skip set and red control remain mandatory.
func verifiedFooter(text string, o *regression.Observation) string {
	if o.Suite != "unittest" || o.CaseSet == "" || o.Skipped == 0 {
		return text
	}
	m := unittestSummary.FindStringSubmatch(text)
	if m == nil || m[1] != strconv.Itoa(o.Total+o.Skipped) || m[2] != strconv.Itoa(o.Skipped) {
		return text
	}
	return strings.Replace(text, m[0], "", 1)
}

// Ignore only a complete statement about the candidate tester's remit.
// This never waives the red comparison or removes findings about this run.
const (
	scopeStart = `(?m)(^|[。；;]|^[ \t]*[0-9]+[.、][ \t]*)[ \t]*`
	// An optional no-edit notice in the same sentence supplies no
	// evidence on its own. Keep the object explicit for an implicit subject.
	noEdit         = `未修改(?:交付|项目)?文件`
	separator      = `[，,][ \t]*`
	noControl      = `未(?:实际)?(?:执行|运行)(?:旧版|基线)`
	withSubject    = `(?:本(?:节点|轮|次)|按(?:本节点要求|分工))` + noControl + `(?:对照)?`
	notRunBaseline = `(?:` + noEdit + separator + `)?(?:` + withSubject + `|` + noControl + `对照)(?:` + separator + noEdit + `)?`
	// Only a future control step may own the comparison. Match the complete
	// role statement so that it cannot itself count as a test observation.
	controlOwner    = `(?:后续步骤|下一步|独立步骤|指定对照步骤)`
	assignedControl = `(?:旧版|基线)(?:(?:实际)?(?:对照|执行)|实测)(?:按节点分工)?(?:由` + controlOwner + `(?:执行|验证)|留给` + controlOwner + `)`
	scopeEnd        = `[ \t]*(?:[。；;]|$)`
	// An explicit refusal to predict the old result also identifies the
	// omitted run. Never discard an unqualified "did not run" or a
	// claim about tests for the candidate.
	noPrediction = `(?:` + withSubject + `|` + noControl + `(?:对照)?)` + separator +
		`不(?:推断|推测|假设)(?:其结果|(?:旧版|基线)(?:结果|会失败))`
)

var (
	deferredControl = regexp.MustCompile(scopeStart + `(?:` + assignedControl + separator + `)?(?:` + notRunBaseline + `|` + noPrediction + `)` + scopeEnd)
	testsOnlyScope  = regexp.MustCompile(scopeStart + notRunBaseline + `(?:[，,]不(?:推断|假设)(?:旧版|旧实现|基线)会失败)?` + scopeEnd)
)

// A read-only review is not itself a test run. Ignore an explicit statement
// of that scope only after checking both machine observations. Preserve all
// actual findings (including any other negative statements) for validation.
func (r *Run) coverage(kind, text string) error {
	// Some regressions explicitly exercise a skip inside a nested runner.
	// Only recognize its reported counts for that criterion, and only
	// when the outer runner actually completed. Preserve every other cue.
	test := r.Previous(Test)
	if s := r.Step(); s != nil && s.Kind == Test {
		test = s
	}
	if len(r.RecordFiles()) > 0 && test != nil && test.Observation != nil && test.Observation.Green() {
		if kind == Test {
			if err := checkRecordedClaims(text, test.Observation); err != nil {
				return err
			}
			if requiredSkipped.MatchString(text) || test.Observation.Skipped > 0 && allMustRun.MatchString(r.Goal+"\n"+r.Criteria+"\n"+r.Project.Rules.Test) {
				return errors.New("有要求执行的用例可能被跳过，请核对逐项记录和测试条件")
			}
			text = verifiedFooter(text, test.Observation)
			switch {
			case len(r.ControlFiles) != 0 && r.localTests():
				text = deferredControl.ReplaceAllString(text, "$1")
			case len(r.TestOnlyFiles) != 0 && r.testOnly():
				// There is no comparison on a tests-only delivery. Do not
				// accept a claim that another role will perform one later.
				text = testsOnlyScope.ReplaceAllString(text, "$1")
			}
		}
		lines := strings.Split(text, "\n")
		criteria := requirements(r.Criteria)
		for i, line := range lines {
			if i < len(criteria) {
				line = expectedRejection(criteria[i], line)
				if kind == Test && test.Observation.Skipped == 0 && test.Observation.CaseSet != "" && test.Observation.TestScope != "" {
					line = expectedSetupResult(criteria[i], line)
					if test.Observation.Suite == "pytest" {
						line = expectedSubtestCounts(criteria[i], line)
					}
				}
				lines[i] = line
			}
			if i < len(criteria) && skipScenario.MatchString(criteria[i]) {
				line = nestedSkip.ReplaceAllString(line, "$1$2$3")
				line = assertedCounts.ReplaceAllString(line, "断言内层通过和预期跳过数")
				line = assertedArgs.ReplaceAllString(line, "断言内层通过和预期跳过数")
				line = skipType.ReplaceAllString(line, "异常类型")
				// An explicit test ID or expected skip message describes
				// the behavior under test. Keep adjacent counts and findings.
				// A named fixture can also be the subject of a call in a
				// probe. A standalone skipped status is still a finding.
				if skipParameter.MatchString(line) {
					line = skipSubject.ReplaceAllString(line, "该参数调用 pytest.skip")
				}
				line = skipParameter.ReplaceAllStringFunc(line, func(id string) string {
					return strings.ReplaceAll(strings.ToLower(id), "skipped", "跳过参数")
				})
				line = skipMessage.ReplaceAllString(line, "$1$2")
				line = assertedReason.ReplaceAllString(line, "$1$2")
				lines[i] = skipDiagnostic.ReplaceAllString(line, "${1}跳过原因")
			}
		}
		text = strings.Join(lines, "\n")
	}
	if kind == Review && r.recordedTests() {
		lines := strings.Split(text, "\n")
		for i, line := range lines {
			sentences := strings.Split(line, "。")
			for j, sentence := range sentences {
				// With a verified red control a failure on the baseline is
				// expected. Never discount a failure on the candidate.
				sentence = oldFailure.ReplaceAllStringFunc(sentence, func(clause string) string {
					if len(r.ControlFiles) == 0 || currentFinding.MatchString(clause) {
						return clause
					}
					return oldFailure.ReplaceAllString(clause, "$1$2")
				})
				sentences[j] = sentence
				// An item explicitly led by "推演" may end with a separate
				// disclosure. Do not drop a subject such as "外层测试".
				method := strings.TrimSpace(sentence)
				if j > 0 && (method == "未实际运行" || method == "未实际执行") &&
					(strings.Contains(sentences[0], "推演：") || strings.Contains(line, "本版观察：推演：")) {
					sentences[j] = ""
					continue
				}
				if span := noRerun.FindStringIndex(sentence); span != nil && reviewScope.MatchString(sentence) && !runnerOmission.MatchString(strings.ReplaceAll(sentence, "本版观察：", "")) {
					// Keep the actual derivation following a short method
					// disclosure so its contents are still checked.
					if strings.HasSuffix(sentence[:span[1]], "：") && strings.Contains(sentence[:span[0]], "推演") && strings.TrimSpace(sentence[span[1]:]) != "" {
						sentences[j] = sentence[:span[0]] + "：" + sentence[span[1]:]
					} else if !evidence.Conflict(noRerun.ReplaceAllString(sentence, "")) {
						sentences[j] = ""
					}
				}
			}
			lines[i] = strings.Join(sentences, "。")
		}
		text = strings.Join(lines, "\n")
	}
	return checkCoverage(r.Criteria, text)
}

func (r Run) localTests() bool {
	return r.Project.Mode == Git && r.Project.Check == "" && r.Reference == "" && !platformTest.MatchString(r.Project.Rules.Test)
}

func (r Run) testOnly() bool {
	return r.localTests() && testsOnly.MatchString(r.Goal+"\n"+r.Criteria)
}

func (r Run) WantsControl() bool {
	text := r.Title + "\n" + r.Goal + "\n" + r.Criteria
	return r.localTests() && !r.testOnly() && (bug.MatchString(text) || issue.MatchString(text) && symptom.MatchString(text))
}

// WantsTestRecord also covers an explicit test-only change, where there
// is no implementation difference on which to run a regression control.
func (r Run) WantsTestRecord() bool { return r.testOnly() || r.WantsControl() }

func (r Run) RecordFiles() []string {
	if len(r.ControlFiles) != 0 {
		return r.ControlFiles
	}
	return r.TestOnlyFiles
}

func (r *Run) recordedTests() bool {
	if len(r.ControlFiles) != 0 {
		return len(r.TestOnlyFiles) == 0 && r.CheckControl() == nil
	}
	t := r.Previous(Test)
	return len(r.TestOnlyFiles) > 0 && t != nil && t.State == "passed" && t.Version == r.Head &&
		t.Task != "" && t.Observation != nil && t.Observation.Green()
}

// Called only on the frozen diff. Insert the comparison before review.
// Unrecognized diffs are not evidence that a regression test was added.
func (r *Run) SetControl(source bool, files []string, now time.Time) bool {
	if r.testOnly() {
		if source || len(files) == 0 {
			r.reject("要求只交付测试，但识别到实现改动或没有可运行的测试文件。请核对本次改动。", now)
			return false
		}
		r.TestOnlyFiles = slices.Clone(files)
		return true
	}
	if !r.WantsControl() {
		return true
	}
	if !source {
		if len(files) > 0 {
			r.Block("本次只识别到测试改动，无法证明旧实现与候选行为不同，请核对修复范围后退回修改", now)
			return false
		}
		if r.Head == r.Base {
			r.Block("本次修复没有交付改动，请确认复现条件和基线再退回修改", now)
			return false
		}
		if requestTests.MatchString(r.Title + "\n" + r.Goal + "\n" + r.Criteria) {
			r.reject("明确要求补回归测试，但未识别出可运行的测试文件和实现改动。请核对文件类型与交付范围。", now)
			return false
		}
		return true
	}
	if len(files) == 0 {
		r.reject("实现有改动，但没有找到新增或更新的回归用例。请补充能在旧版检出缺陷的可运行测试。", now)
		return false
	}
	r.ControlFiles = slices.Clone(files)
	r.Steps = slices.Insert(r.Steps, r.Current+2, stage(ControlTest, "旧版回归对照"))
	// A first patch can also fix the reported example and break a previously
	// correct input. Pin both reviews here, before any verdict is available.
	r.CompareBehavior = true
	r.Steps = slices.Insert(r.Steps, len(r.Steps)-1, stage(Review, "兼容性复核"))
	return true
}

func (r *Run) reject(reason string, now time.Time) {
	s := r.Step()
	if r.Repairs >= MaxRepairs {
		r.Block("已达到自动返工上限，请核对结果。"+reason, now)
		return
	}
	s.Output, s.State, s.Ended = reason, "rejected", now.UnixMilli()
	r.Current++
	r.Repairs++
	r.rework(reason)
}

func (r *Run) CheckControl() error {
	test, control := r.Previous(Test), r.Previous(ControlTest)
	if test == nil || control == nil || test.Task == "" || control.Task == "" || test.Task == control.Task ||
		test.Version != r.Head || control.Version != r.Head || test.Observation == nil || control.Observation == nil {
		return errors.New("本次交付缺少候选和旧版的独立回归记录")
	}
	return regression.Compare(*test.Observation, *control.Observation)
}

// A drift can originate in the candidate itself. After explicit confirmation
// recheck the existing seal and collect a new pair. Do not replace the old
// receipts, re-run the editor, or enqueue an external operation.
func (r *Run) restartComparison(q Command) error {
	test, control := r.Previous(Test), r.Step()
	if !r.localTests() || len(r.ControlFiles) == 0 || len(r.TestOnlyFiles) != 0 || r.Head == "" || q.Version != r.Head ||
		control == nil || control.Kind != ControlTest || control.State != "failed" || control.Task == "" || control.Version != r.Head ||
		test == nil || test.State != "passed" || test.Version != r.Head || test.Task == "" || test.Task == control.Task ||
		test.Observation == nil || control.Observation == nil || test.Observation.RuntimeID == control.Observation.RuntimeID {
		return errors.New("仅能对测试环境不一致的当前本地版本重新对照，请刷新后核对")
	}
	if q.Feedback == "" {
		return errors.New("请说明两边应使用的本地测试环境，不要填写凭据")
	}
	a, b := stage(Test, test.Title), stage(ControlTest, control.Title)
	a.Instruction, b.Instruction = q.Feedback, q.Feedback
	r.Current++
	r.Steps = slices.Insert(r.Steps, r.Current, stage(Freeze, "复查交付版本"), a, b)
	r.FormatRetries = 0
	return nil
}

func (r *Run) controlResult(text string, now time.Time) {
	var d struct {
		Status   string `json:"status"`
		Version  string `json:"version"`
		Evidence string `json:"evidence"`
	}
	if err := agentjson.DecodeReply(text, &d); err != nil {
		r.Block(err.Error(), now)
		return
	}
	if r.Head == "" || d.Version != r.Head || clean(&d.Evidence, "对照依据", 4000, true) != nil || agentjson.BareVerdict(d.Evidence) {
		r.Block("对照版本或失败依据不完整，请核对原任务", now)
		return
	}
	if d.Status == "blocked" {
		r.Block(d.Evidence, now)
		return
	}
	test, control := r.Previous(Test), r.Step()
	if test == nil || test.Observation == nil || control.Observation == nil {
		r.Block("缺少本次回归对照的测试记录", now)
		return
	}
	if err := regression.Compare(*test.Observation, *control.Observation); err != nil {
		if errors.Is(err, regression.ErrIneffective) {
			r.reject(err.Error(), now)
		} else if errors.Is(err, regression.ErrInterrupted) && d.Status == "reproduced" && !unreproduced.MatchString(d.Evidence) {
			// Only return a diagnosed local test failure to the implementer.
			// Never accept a partial run or retry a mere infrastructure error.
			r.reject(err.Error()+"\n"+d.Evidence, now)
		} else {
			r.Block(err.Error(), now)
		}
		return
	}
	switch d.Status {
	case "reproduced":
		if unreproduced.MatchString(d.Evidence) {
			r.Block("旧版失败与复现依据不一致，请确认失败是否来自本次修复的缺陷", now)
			return
		}
		r.Complete(d.Evidence, now)
	case "rework":
		r.reject(d.Evidence, now)
	default:
		r.Block("对照必须说明是否实际复现原缺陷", now)
	}
}
