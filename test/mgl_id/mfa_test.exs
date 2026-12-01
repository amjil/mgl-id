defmodule MglId.MfaTest do
  use MglId.DataCase, async: true

  alias MglId.{Fixtures, Mfa, Repo}

  test "setup confirm and verify totp" do
    {:ok, user} = Fixtures.register_user(%{username: Fixtures.unique_username()})
    {:ok, user, secret, uri} = Mfa.begin_setup(user)
    assert uri =~ "otpauth://"

    code = NimbleTOTP.verification_code(secret)
    assert {:ok, user} = Mfa.confirm_setup(user, code)
    assert Mfa.enabled?(user)

    # Same TOTP window is already claimed during confirm_setup
    assert {:error, :invalid_code} = Mfa.verify(user, code)

    # Simulate a later window so a fresh code can be accepted
    prior = DateTime.add(DateTime.utc_now(), -60, :second)

    {:ok, user} =
      user
      |> Ecto.Changeset.change(%{totp_last_used_at: prior})
      |> Repo.update()

    assert :ok = Mfa.verify(user, NimbleTOTP.verification_code(secret))
  end
end
