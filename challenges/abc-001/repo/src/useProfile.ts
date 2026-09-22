import { useEffect, useState } from "react";

import { fetchProfile, type Profile } from "./api";

export function useProfile(userId: string) {
  const [profile, setProfile] = useState<Profile | null>(null);
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);
  const options = { userId, fields: ["name", "email"] as const };

  useEffect(() => {
    let cancelled = false;

    setIsLoading(true);
    fetchProfile(options)
      .then((nextProfile) => {
        if (!cancelled) {
          setProfile(nextProfile);
        }
      })
      .catch((reason: unknown) => {
        if (!cancelled) {
          setError(reason instanceof Error ? reason : new Error("Unable to load profile"));
        }
      })
      .finally(() => {
        if (!cancelled) {
          setIsLoading(false);
        }
      });

    return () => {
      cancelled = true;
    };
  }, [options]);

  return { profile, isLoading, error };
}
