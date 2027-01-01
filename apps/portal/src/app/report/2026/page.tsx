import type { Metadata } from "next";
import AnnualReportDeck from "@/components/annual-report/annual-report-deck";
import { ANNUAL_REPORT_TITLE } from "@/data/annual-report-2026";

export const metadata: Metadata = {
  title: ANNUAL_REPORT_TITLE,
  description:
    "HENU Kit 2026 年度 · 秋季学期报告：汇总阿里云 ESA 边缘请求、资料库 21 次发布与下载热潮、刷题 24 小时节律、校园共建与三仓代码提交。",
  alternates: {
    canonical: "/report/2026",
  },
};

export default function AnnualReport2026Page() {
  return <AnnualReportDeck />;
}
