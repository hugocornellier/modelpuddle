import { useProfile } from "./useProfile";

interface SettingsPageProps {
  userId: string;
}

export function SettingsPage({ userId }: SettingsPageProps) {
  const { profile, isLoading, error } = useProfile(userId);

  if (error) {
    return <p role="alert">Could not load profile.</p>;
  }

  if (isLoading && !profile) {
    return <p role="status">Loading profile…</p>;
  }

  if (!profile) {
    return null;
  }

  return (
    <main>
      <h1>Settings</h1>
      <dl>
        <dt>Name</dt>
        <dd>{profile.name}</dd>
        <dt>Email</dt>
        <dd>{profile.email}</dd>
      </dl>
    </main>
  );
}
