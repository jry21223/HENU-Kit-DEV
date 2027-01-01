import { describe, expect, it } from "vitest";
import {
  EXAM_SCOPE_MCP_ENDPOINT,
  buildExamScopeAgentPrompt,
  createInitialSubmissionForm,
  detectSensitiveInfo,
  formatSubmissionDraft,
  validateSubmissionForm,
  type ExamScopeSubmissionForm,
} from "./submission";

describe("detectSensitiveInfo", () => {
  it("flags mainland mobile phone numbers, emails, QQ numbers, WeChat IDs, ID cards, and 10-digit student IDs", () => {
    expect(detectSensitiveInfo("老师电话 13812345678 联系")).toContain("手机号");
    expect(detectSensitiveInfo("发邮件到 teacher@henu.edu.cn")).toContain("邮箱");
    expect(detectSensitiveInfo("详细见 QQ群 987654321")).toContain("QQ 群号");
    expect(detectSensitiveInfo("微信号: henu_helper12")).toContain("微信号");
    expect(detectSensitiveInfo("身份证 41020219990101123X")).toContain("身份证号");
    expect(detectSensitiveInfo("学号 2024123456 整理")).toContain("10 位学号");
    expect(detectSensitiveInfo("第 1-4 章为主，大题 15 分，约 300-400 字")).toEqual([]);
  });
});

describe("validateSubmissionForm", () => {
  const validForm: ExamScopeSubmissionForm = {
    termLabel: "2026 冬",
    collegeName: "软件学院",
    courseName: "操作系统",
    questionPattern: "单选 20 分，简答 30 分，综合题 50 分",
    scopeDetail: "重点复习进程调度、死锁处理、虚拟内存分页置换与文件系统章节。",
    sourceType: "teacher_lecture",
    contributorHandle: "开封复习小分队",
  };

  it("accepts a clean complete submission", () => {
    const result = validateSubmissionForm(validForm);
    expect(result.valid).toBe(true);
    expect(result.errors).toEqual({});
  });

  it("reports missing required fields clearly", () => {
    const empty = createInitialSubmissionForm();
    const result = validateSubmissionForm({
      ...empty,
      termLabel: "",
      collegeName: "",
      courseName: "",
      scopeDetail: "太短",
    });

    expect(result.valid).toBe(false);
    expect(result.errors.termLabel).toBeTruthy();
    expect(result.errors.collegeName).toBeTruthy();
    expect(result.errors.courseName).toBeTruthy();
    expect(result.errors.scopeDetail).toBeTruthy();
  });

  it("blocks submissions containing private phone numbers, emails, or QQ group numbers", () => {
    const withPhone = validateSubmissionForm({
      ...validForm,
      scopeDetail: "第三章不考，如有问题联系 13900112233 确认。",
    });
    expect(withPhone.valid).toBe(false);
    expect(withPhone.errors.scopeDetail).toContain("手机号");

    const withEmail = validateSubmissionForm({
      ...validForm,
      contributorHandle: "student@henu.edu.cn",
    });
    expect(withEmail.valid).toBe(false);
    expect(withEmail.errors.contributorHandle).toContain("邮箱");

    const withQq = validateSubmissionForm({
      ...validForm,
      questionPattern: "见课程QQ群123456789公告",
    });
    expect(withQq.valid).toBe(false);
    expect(withQq.errors.questionPattern).toContain("QQ 群号");
  });
});

describe("formatSubmissionDraft", () => {
  it("formats a clean review-ready markdown draft with default anonymous attribution", () => {
    const draft = formatSubmissionDraft({
      termLabel: "2026 冬",
      collegeName: "软件学院",
      courseName: "Python 开发与应用",
      questionPattern: "选择 30 分 + 读程序 30 分 + 编程 40 分",
      scopeDetail: "考查前八章，重点在列表推导式、字典操作、函数参数与文件读写。",
      sourceType: "class_announcement",
      contributorHandle: "",
    });

    expect(draft).toContain("【期末范围投稿草稿】");
    expect(draft).toContain("学期：2026 冬");
    expect(draft).toContain("学院：软件学院");
    expect(draft).toContain("课程：Python 开发与应用");
    expect(draft).toContain("来源类型：课程通知或课件整理");
    expect(draft).toContain("公开署名：匿名同学");
    expect(draft).toContain("审核状态：待人工核实");
  });
});

describe("buildExamScopeAgentPrompt", () => {
  it("points to the writable /mcp/library endpoint and real exam_scope tools with dynamic context", () => {
    const prompt = buildExamScopeAgentPrompt({
      termLabel: "2026 冬",
      collegeName: "人工智能学院",
      courseName: "数据结构",
      targetSlug: "data-structures",
    });

    expect(prompt).toContain(EXAM_SCOPE_MCP_ENDPOINT);
    expect(prompt).toContain("https://henukit.cn/mcp/library");
    expect(prompt).toContain("exam_scope_list");
    expect(prompt).toContain("exam_scope_get");
    expect(prompt).toContain("exam_scope_submit");
    expect(prompt).toContain("term：2026-winter");
    expect(prompt).toContain("college：人工智能学院");
    expect(prompt).toContain("course_name：数据结构");
    expect(prompt).toContain("target_slug：data-structures");
    expect(prompt).toContain("question_types_note");
    expect(prompt).toContain("excluded_topics");
    expect(prompt).toContain("严禁包含");
    expect(prompt).toContain("暂无 MCP 上传工具");
    expect(detectSensitiveInfo(prompt)).toEqual([]);
  });

  it("uses sensible defaults without inventing missing course or college values", () => {
    const prompt = buildExamScopeAgentPrompt();
    expect(prompt).toContain("term：2026-winter");
    expect(prompt).not.toContain("target_slug：");
    expect(prompt).not.toContain("course_name：");
    expect(prompt).not.toContain("college：");
  });
});
