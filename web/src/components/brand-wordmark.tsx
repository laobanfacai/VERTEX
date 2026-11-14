import Image from "next/image";

import { cn } from "@/lib/utils";

export function BrandWordmark({ className }: { className?: string }) {
  return (
    <Image
      src="/brand/lockup-dark.png"
      alt="黑帽互联"
      width={1174}
      height={380}
      unoptimized
      className={cn("h-auto w-40 dark:invert", className)}
    />
  );
}
