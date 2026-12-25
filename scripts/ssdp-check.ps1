param(
    [string]$ST = "urn:schemas-upnp-org:device:MediaServer:1",
    [string]$Group = "239.255.255.250",
    [int]$Port = 1900,
    [int]$TimeoutMs = 3000,
    [string]$LocalAddress = ""
)

# Real SSDP discovery probe. Run on ANOTHER computer in the same LAN while Dukou
# is serving with DLNA enabled. Windows may not loop multicast M-SEARCH back to
# listeners on the same machine, even when another phone or computer can see it.
#   powershell -ExecutionPolicy Bypass -File scripts/ssdp-check.ps1 -LocalAddress <this-PC-IP>
# It sends a multicast M-SEARCH and prints the first matching HTTP response.
$udp = [System.Net.Sockets.UdpClient]::new([System.Net.Sockets.AddressFamily]::InterNetwork)
try {
    $udp.Client.SetSocketOption(
        [System.Net.Sockets.SocketOptionLevel]::Socket,
        [System.Net.Sockets.SocketOptionName]::ReuseAddress, $true)
    $udp.Client.SetSocketOption(
        [System.Net.Sockets.SocketOptionLevel]::IP,
        [System.Net.Sockets.SocketOptionName]::MulticastLoopback, $true)
    if ($LocalAddress) {
        $localIp = [System.Net.IPAddress]::Parse($LocalAddress)
        $udp.Client.Bind([System.Net.IPEndPoint]::new($localIp, 0))
    }
    $udp.Client.ReceiveTimeout = 300
    $payload = "M-SEARCH * HTTP/1.1`r`nHOST: ${Group}:${Port}`r`nMAN: `"ssdp:discover`"`r`nMX: 1`r`nST: ${ST}`r`n`r`n"
    $bytes = [Text.Encoding]::ASCII.GetBytes($payload)
    $endpoint = [System.Net.IPEndPoint]::new([System.Net.IPAddress]::Parse($Group), $Port)
    $sent = $udp.Send($bytes, $bytes.Length, $endpoint)
    Write-Host "sent $sent bytes, ST=$ST"
    $deadline = [DateTime]::UtcNow.AddMilliseconds($TimeoutMs)
    while ([DateTime]::UtcNow -lt $deadline) {
        $remote = [System.Net.IPEndPoint]::new([System.Net.IPAddress]::Any, 0)
        try {
            $data = $udp.Receive([ref]$remote)
        } catch [System.Net.Sockets.SocketException] {
            continue
        }
        $text = [Text.Encoding]::UTF8.GetString($data)
        if ($text -match '(?m)^HTTP/1\.1 200 OK\r?$') {
            Write-Host "response from $($remote.Address):$($remote.Port)"
            Write-Output ($text.TrimEnd())
            exit 0
        }
    }
    Write-Error "no matching SSDP response within $TimeoutMs ms"
    exit 1
} finally {
    $udp.Dispose()
}
