defmodule MglIdWeb.Plugs.TrustedProxyIp do
  @moduledoc """
  Resolves real client IP from `x-forwarded-for` only when `conn.remote_ip`
  belongs to a configured trusted proxy CIDR/IP.
  """
  import Plug.Conn

  # Default trusts loopback only; override via config :mgl_id, :trusted_proxies
  @default_proxies ["127.0.0.1/32", "::1/128"]

  def init(opts), do: opts

  def call(conn, _opts) do
    case resolve_ip(conn.remote_ip, get_req_header(conn, "x-forwarded-for")) do
      nil -> conn
      ip -> %{conn | remote_ip: ip}
    end
  end

  @doc """
  Resolve client IP string from LiveView connect_info (:peer_data and :x_headers).
  """
  def from_connect_info(peer_data, x_headers) do
    remote_ip = is_map(peer_data) && Map.get(peer_data, :address)

    xff =
      (x_headers || [])
      |> Enum.filter(fn {k, _} -> String.downcase(k) == "x-forwarded-for" end)
      |> Enum.map(fn {_, v} -> v end)

    case resolve_ip(remote_ip, xff) do
      nil -> nil
      ip -> ip |> :inet.ntoa() |> to_string()
    end
  end

  defp resolve_ip(nil, _xff), do: nil

  defp resolve_ip(remote_ip, xff_headers) do
    proxies = trusted_proxies()

    if trusted?(remote_ip, proxies) and xff_headers != [] do
      candidates =
        xff_headers
        |> Enum.flat_map(&String.split(&1, ",", trim: true))
        |> Enum.map(&String.trim/1)
        |> Enum.map(&parse_ip/1)
        |> Enum.reject(&is_nil/1)

      # Walk right-to-left skipping trusted hops; first untrusted IP is the client
      candidates
      |> Enum.reverse()
      |> Enum.find(&(not trusted?(&1, proxies)))
      |> Kernel.||(List.first(candidates) || remote_ip)
    else
      remote_ip
    end
  end

  defp trusted_proxies do
    Application.get_env(:mgl_id, :trusted_proxies, @default_proxies)
    |> Enum.map(&parse_cidr/1)
    |> Enum.reject(&is_nil/1)
  end

  defp trusted?(ip, cidrs) do
    Enum.any?(cidrs, &in_cidr?(ip, &1))
  end

  defp parse_cidr(str) when is_binary(str) do
    case String.split(String.trim(str), "/", parts: 2) do
      [ip_str, prefix_str] ->
        with ip when not is_nil(ip) <- parse_ip(ip_str),
             {prefix, ""} <- Integer.parse(prefix_str),
             max_bits = bit_width(ip),
             true <- prefix >= 0 and prefix <= max_bits do
          {ip, prefix}
        else
          _ -> nil
        end

      [ip_str] ->
        case parse_ip(ip_str) do
          nil -> nil
          ip -> {ip, bit_width(ip)}
        end
    end
  end

  defp parse_cidr(_), do: nil

  defp parse_ip(str) when is_binary(str) do
    case :inet.parse_address(String.to_charlist(str)) do
      {:ok, ip} -> ip
      {:error, _} -> nil
    end
  end

  defp bit_width({_, _, _, _}), do: 32
  defp bit_width({_, _, _, _, _, _, _, _}), do: 128

  defp in_cidr?({a1, a2, a3, a4}, {{b1, b2, b3, b4}, prefix}) do
    <<ip_bits::32>> = <<a1, a2, a3, a4>>
    <<net_bits::32>> = <<b1, b2, b3, b4>>
    shift = 32 - prefix
    Bitwise.bsr(ip_bits, shift) == Bitwise.bsr(net_bits, shift)
  end

  defp in_cidr?(
         {a1, a2, a3, a4, a5, a6, a7, a8},
         {{b1, b2, b3, b4, b5, b6, b7, b8}, prefix}
       ) do
    <<ip_bits::128>> = <<a1::16, a2::16, a3::16, a4::16, a5::16, a6::16, a7::16, a8::16>>
    <<net_bits::128>> = <<b1::16, b2::16, b3::16, b4::16, b5::16, b6::16, b7::16, b8::16>>
    shift = 128 - prefix
    Bitwise.bsr(ip_bits, shift) == Bitwise.bsr(net_bits, shift)
  end

  defp in_cidr?(_, _), do: false
end
