import type { Metadata } from "next";
import ExamScopeWall from "@/components/exam-scope/exam-scope-wall";
import { examScopeMetadata } from "@/lib/seo";

export const metadata: Metadata = examScopeMetadata;

export default function ExamScopePage() {
  return <ExamScopeWall />;
}
