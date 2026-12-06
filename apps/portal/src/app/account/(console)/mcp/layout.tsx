import type { Metadata } from "next";
import { pageTitle } from "@/lib/seo";

export const metadata: Metadata = { title: pageTitle("外部接入", "account") };

export default function McpLayout({ children }: { children: React.ReactNode }) {
  return children;
}
