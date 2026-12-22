import type { Metadata } from "next";
import ResponsiveHome from "@/components/mobile/workbench";
import Navbar from "@/components/navbar";
import Hero from "@/components/hero";
import SectionLibrary from "@/components/section-library";
import SectionPractice from "@/components/section-practice";
import SectionFood from "@/components/section-food";
import SectionCampus from "@/components/section-campus";
import SectionCareer from "@/components/section-career";
import Footer from "@/components/footer";
import { homeMetadata } from "@/lib/seo";

export const metadata: Metadata = homeMetadata;

export default function Home() {
  return (
    <ResponsiveHome>
      <Navbar />
      <main>
        <Hero />
        <SectionLibrary />
        <SectionPractice />
        <SectionFood />
        <SectionCampus />
        <SectionCareer />
      </main>
      <Footer copyrightYear={new Date().getUTCFullYear()} />
    </ResponsiveHome>
  );
}
