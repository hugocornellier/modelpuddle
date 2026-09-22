export interface Profile {
  id: string;
  name: string;
  email: string;
}

export interface ProfileOptions {
  userId: string;
  fields: readonly (keyof Profile)[];
}

export async function fetchProfile(options: ProfileOptions): Promise<Profile> {
  const fields = options.fields.join(",");
  const response = await fetch(
    `/api/users/${encodeURIComponent(options.userId)}?fields=${encodeURIComponent(fields)}`,
    {
      headers: { Accept: "application/json" },
    },
  );

  if (!response.ok) {
    throw new Error(`Profile request failed with status ${response.status}`);
  }

  return (await response.json()) as Profile;
}
