defmodule MglId.Crypto do
  @moduledoc """
  Token hashing and contact encryption helpers.
  Never log plaintext secrets or tokens.
  """

  @doc "Generate a high-entropy URL-safe token."
  def generate_token(bytes \\ 32) do
    :crypto.strong_rand_bytes(bytes) |> Base.url_encode64(padding: false)
  end

  def hash_token(token) when is_binary(token) do
    :crypto.hash(:sha256, token) |> Base.encode16(case: :lower)
  end

  def encrypt(plaintext) when is_binary(plaintext) do
    Plug.Crypto.MessageEncryptor.encrypt(plaintext, encryption_key(), signing_key())
  end

  def decrypt(ciphertext) when is_binary(ciphertext) do
    case Plug.Crypto.MessageEncryptor.decrypt(ciphertext, encryption_key(), signing_key()) do
      {:ok, plaintext} ->
        {:ok, plaintext}

      :error ->
        # Fallback for legacy ciphertexts encrypted with static signing_salt
        case Plug.Crypto.MessageEncryptor.decrypt(
               ciphertext,
               legacy_encryption_key(),
               legacy_signing_salt()
             ) do
          {:ok, plaintext} -> {:ok, plaintext}
          :error -> {:error, :invalid}
        end
    end
  end

  def hmac(value) when is_binary(value) do
    :crypto.mac(:hmac, :sha256, hmac_key(), String.downcase(String.trim(value)))
    |> Base.encode16(case: :lower)
  end

  defp encryption_key do
    derive_subkey(raw_encryption_secret(), "mgl-id:enc:v2")
  end

  defp signing_key do
    derive_subkey(raw_encryption_secret(), "mgl-id:sign:v2")
  end

  defp legacy_encryption_key do
    binary_part_key(raw_encryption_secret(), 32)
  end

  defp legacy_signing_salt do
    (Application.get_env(:mgl_id, :token_signing_salt) || "mgl-id-contact-v1")
    |> binary_part_key(32)
  end

  defp hmac_key do
    secret = raw_hmac_secret()
    ("hmac:" <> to_string(secret)) |> binary_part_key(32)
  end

  defp raw_encryption_secret do
    case Application.get_env(:mgl_id, :token_encryption_key) do
      key when is_binary(key) and byte_size(key) > 0 ->
        key

      _ ->
        if Application.get_env(:mgl_id, :require_dedicated_crypto_keys, false) do
          raise "TOKEN_ENCRYPTION_KEY is required in production"
        else
          Application.get_env(:mgl_id, MglIdWeb.Endpoint)[:secret_key_base]
        end
    end
  end

  defp raw_hmac_secret do
    case Application.get_env(:mgl_id, :contact_hmac_key) do
      key when is_binary(key) and byte_size(key) > 0 ->
        key

      _ ->
        if Application.get_env(:mgl_id, :require_dedicated_crypto_keys, false) do
          raise "CONTACT_HMAC_KEY is required in production"
        else
          Application.get_env(:mgl_id, MglIdWeb.Endpoint)[:secret_key_base]
        end
    end
  end

  defp derive_subkey(secret, context) when is_binary(secret) and is_binary(context) do
    :crypto.mac(:hmac, :sha256, secret, context)
  end

  defp binary_part_key(source, size) when is_binary(source) do
    hash = :crypto.hash(:sha256, source)
    if byte_size(hash) >= size, do: binary_part(hash, 0, size), else: hash
  end
end
