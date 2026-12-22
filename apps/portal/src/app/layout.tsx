import { Suspense } from "react";
import { MobileNavigation } from "@/components/mobile/navigation";
import { androidBootstrap } from "@/components/mobile/android";
import type { Metadata } from "next";
import LangBotWidget from "@/components/langbot-widget";
import ScrollMemory from "@/components/scroll-memory";
import { siteMetadata, websiteStructuredData } from "@/lib/seo";
import { fontVariables } from "./fonts";
import "./globals.css";
import "@/components/mobile/mobile.css";

export const metadata: Metadata = siteMetadata;

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  const structuredData = JSON.stringify(websiteStructuredData()).replace(
    /</g,
    "\\u003c"
  );

  return (
    <html
      lang="zh-CN" suppressHydrationWarning
      className={`${fontVariables} h-full antialiased`}
    >
      <body className="min-h-full">
        <script dangerouslySetInnerHTML={{ __html: androidBootstrap }} />
        <script
          type="application/ld+json"
          dangerouslySetInnerHTML={{ __html: structuredData }}
        />
        <ScrollMemory />
        {children}
        <Suspense fallback={null}><MobileNavigation /></Suspense>
        <LangBotWidget />
      </body>
    </html>
  );
}
