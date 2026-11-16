package campusgraph

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

var englishMultipleTopics = regexp.MustCompile(`(?i)\b(and|both|compare|versus|separately|as well as)\b`)

var intentDatePattern = regexp.MustCompile(`(?:20\d{2}[-/.年]\d{1,2}(?:[-/.月]\d{1,2}日?)?|\d{1,2}月\d{1,2}日|今天|明天|本周|本学期)`)

var campusDepartmentKeywords = []struct {
	id       fact.DepartmentID
	keywords []string
}{
	{fact.DepartmentJWC, []string{"dept_jwc", "教务处", "教务", "选课", "退课", "academic transcript", "final assessment", "census date", "special consideration"}},
	{fact.DepartmentXSC, []string{"dept_xsc", "学生处", "奖学金", "学生事务", "library", "student complaint", "disability support", "counselling"}},
	{fact.DepartmentCWC, []string{"dept_cwc", "财务处", "财务", "学费", "退费", "refund", "course fees", "tuition fees", "ssaf"}},
	{fact.DepartmentRSC, []string{"dept_rsc", "人事处", "人事", "payslip", "pay slip", "employee self service", "hybrid work"}},
	{fact.DepartmentYJSY, []string{"dept_yjsy", "研究生院", "研究生", "graduate research", "thesis submission"}},
	{fact.DepartmentZFXY, []string{"dept_zfxy", "中法学院", "中法", "开题答辩", "monash abroad", "semester exchange", "study abroad", "os-help"}},
	{fact.DepartmentHQAQ, []string{"dept_hqaq", "后勤与安全保卫部", "后勤", "安保", "宿舍", "防汛", "暴雨", "campus emergency", "campus security", "accommodation", "severe weather"}},
}

func enrichIntentProposal(query string, proposal IntentProposal) IntentProposal {
	query = strings.TrimSpace(query)
	proposal.Confidence = clampConfidence(proposal.Confidence)
	proposal.Entities.Departments = uniqueDepartments(append(
		proposal.Entities.Departments, detectCampusDepartments(query)...))
	if proposal.Entities.Date == "" {
		proposal.Entities.Date = intentDatePattern.FindString(query)
	}
	if proposal.Entities.Document == "" {
		proposal.Entities.Document = detectNamedEntity(query, []string{"办法", "规定", "通知", "公告", "指南", "手册", "流程"})
	}
	if proposal.Entities.Location == "" {
		proposal.Entities.Location = detectNamedEntity(query, []string{"校区", "校园", "宿舍", "教学楼", "图书馆", "办公室"})
	}
	proposal.Entities.Keywords = uniqueStrings(append(proposal.Entities.Keywords, campusKeywords(query)...))
	if proposal.Domain == "" {
		proposal.Domain, proposal.Action = classifyCampusDomain(query)
	}
	return applyIntentPolicy(query, proposal)
}

// applyIntentPolicy keeps unambiguous business boundaries deterministic while
// leaving semantic extraction to the model. Department entities may be inferred
// from topic words, so their count alone must never turn a knowledge question
// into a multi-department request.
func applyIntentPolicy(query string, proposal IntentProposal) IntentProposal {
	if proposal.Type == IntentClarificationResponse {
		return proposal
	}
	if proposal.Type == IntentFallback && proposal.ReasonCode == "invalid_intent_model_output" {
		return proposal
	}
	if explicitlyRequestsMultipleDepartments(query, proposal.Entities.Departments) {
		proposal.Type = IntentMultiDepartmentQuery
		return proposal
	}
	if proposal.Type == IntentMultiDepartmentQuery ||
		(proposal.Type == IntentFallback && isCampusKnowledgeQuery(query, proposal)) {
		proposal.Type = IntentKnowledgeQuery
		proposal.ReasonCode = "intent_policy_guard_knowledge_query"
	}
	return proposal
}

func recoverInvalidIntentWithExplicitRoute(query string, structured StructuredInput, proposal IntentProposal) IntentProposal {
	if proposal.Type != IntentFallback || proposal.ReasonCode != "invalid_intent_model_output" ||
		len(uniqueDepartments(structured.RequestedDepartments)) == 0 || !isCampusKnowledgeQuery(query, proposal) {
		return proposal
	}
	proposal.Type = IntentKnowledgeQuery
	proposal.Confidence = max(proposal.Confidence, 0.75)
	proposal.ReasonCode = "intent_policy_guard_invalid_model_output"
	return proposal
}

func explicitlyRequestsMultipleDepartments(query string, departments []fact.DepartmentID) bool {
	if len(uniqueDepartments(departments)) < 2 {
		return false
	}
	return englishMultipleTopics.MatchString(query) || containsAny(query, "分别", "区别", "比较", "对比", "以及", "同时", "协同", "协作", "共同", "各自", "和")
}

func isCampusKnowledgeQuery(query string, proposal IntentProposal) bool {
	query = strings.TrimSpace(query)
	if query == "" {
		return false
	}
	if len(proposal.Entities.Departments) > 0 {
		return true
	}
	return containsAny(query,
		"学校", "校园", "学院", "部门", "政策", "制度", "规定", "办法", "通知", "公告",
		"流程", "手续", "申请", "条件", "要求", "奖学金", "毕业", "开题", "答辩", "宿舍",
		"防汛", "防台", "应急", "场馆", "图书馆", "暂停开放")
}

func detectCampusDepartments(query string) []fact.DepartmentID {
	lower := strings.ToLower(query)
	result := make([]fact.DepartmentID, 0, 2)
	for _, rule := range campusDepartmentKeywords {
		for _, keyword := range rule.keywords {
			if strings.Contains(lower, strings.ToLower(keyword)) {
				result = append(result, rule.id)
				break
			}
		}
	}
	return uniqueDepartments(result)
}

func classifyCampusDomain(query string) (string, string) {
	switch {
	case containsAny(query, "通知", "公告", "通报"):
		return "administrative_notice", "search"
	case containsAny(query, "怎么办", "如何办理", "流程", "手续"):
		return "administrative_procedure", "explain"
	case containsAny(query, "文件", "文档", "办法", "规定", "指南"):
		return "campus_document", "search"
	case len(detectCampusDepartments(query)) > 0:
		return "department_service", "query"
	default:
		return "campus_policy", "query"
	}
}

func detectNamedEntity(query string, suffixes []string) string {
	fields := strings.FieldsFunc(query, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("，。？！,?!;:；：\"'()[]{}《》", r)
	})
	for _, field := range fields {
		for _, suffix := range suffixes {
			if strings.Contains(field, suffix) && len([]rune(field)) <= 40 {
				return strings.TrimSpace(field)
			}
		}
	}
	return ""
}

func campusKeywords(query string) []string {
	known := []string{"选课", "退课", "退费", "学费", "奖学金", "宿舍", "行李寄存", "防汛", "暴雨", "开题答辩", "报修"}
	result := []string{}
	for _, keyword := range known {
		if strings.Contains(query, keyword) {
			result = append(result, keyword)
		}
	}
	return result
}

func containsAny(value string, candidates ...string) bool {
	for _, candidate := range candidates {
		if strings.Contains(value, candidate) {
			return true
		}
	}
	return false
}
