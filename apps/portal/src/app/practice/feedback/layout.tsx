import type { Metadata } from "next";
import { pageTitle } from "@/lib/seo";

export const metadata: Metadata = {
  title: pageTitle("勘误看板", "practice"),
};

export default function PracticeFeedbackLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return children;
}
