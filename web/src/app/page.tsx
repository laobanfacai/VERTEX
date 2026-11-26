import type { Metadata } from "next";

import { HomeGate } from "./_home/home-gate";

export const metadata: Metadata = {
  title: "Welcome",
};

export default function Page() {
  return <HomeGate />;
}
