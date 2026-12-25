"""End-to-end DLNA/UPnP check against a running Dukou server.

Usage:
    python scripts/dlna-check.py http://127.0.0.1:8080

The check fetches the device description, reads the ContentDirectory endpoint
from it, browses the shared movies, and opens a Range request for the first
video using the exact resource URL and DLNA headers advertised by the server.
Discovery itself is exercised by SSDP responses in the Go protocol tests; a
real phone/television is still the best final interoperability check.
"""
from __future__ import annotations

import json
import sys
import urllib.request
import xml.etree.ElementTree as ET

CD_SERVICE = "urn:schemas-upnp-org:service:ContentDirectory:1"


def require(condition: bool, message: object) -> None:
    """Validate without relying on assert, which python -O removes."""
    if not condition:
        raise AssertionError(message)


def fetch(request: urllib.request.Request) -> tuple[int, dict[str, str], bytes]:
    with urllib.request.urlopen(request, timeout=8) as response:
        return response.status, dict(response.headers), response.read()


def header(headers: dict[str, str], name: str) -> str:
    wanted = name.lower()
    return next((value for key, value in headers.items() if key.lower() == wanted), "")


def local_name(tag: str) -> str:
    return tag.rsplit("}", 1)[-1]


def find_text(node: ET.Element, *name: str) -> str | None:
    for child in node.iter():
        if all(part in local_name(child.tag) for part in name):
            return child.text
    return None


def main() -> int:
    if len(sys.argv) != 2:
        print(__doc__, file=sys.stderr)
        return 2
    base = sys.argv[1].rstrip("/")
    location = base + "/.dukou/dlna/device.xml"
    status, headers, device_body = fetch(urllib.request.Request(location))
    require(status == 200 and "xml" in headers.get("Content-Type", ""), (status, headers))
    device = ET.fromstring(device_body)
    friendly = find_text(device, "friendlyName")
    udn = find_text(device, "UDN")
    control = None
    for service in device.iter():
        if local_name(service.tag) != "service":
            continue
        service_type = find_text(service, "serviceType")
        if service_type == CD_SERVICE:
            control = find_text(service, "controlURL")
            break
    if not control:
        raise AssertionError("ContentDirectory service missing from device description")
    control_url = base + control

    def browse(object_id: str) -> list[ET.Element]:
        args = {
            "ObjectID": object_id,
            "BrowseFlag": "BrowseDirectChildren",
            "Filter": "*",
            "StartingIndex": "0",
            "RequestedCount": "100",
            "SortCriteria": "",
        }
        envelope = (
            '<?xml version="1.0" encoding="utf-8"?>'
            '<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/">'
            "<s:Body>"
            f'<u:Browse xmlns:u="{CD_SERVICE}">'
            + "".join(f"<{key}>{value}</{key}>" for key, value in args.items())
            + "</u:Browse></s:Body></s:Envelope>"
        ).encode("utf-8")
        request = urllib.request.Request(
            control_url,
            data=envelope,
            method="POST",
            headers={
                "Content-Type": 'text/xml; charset="utf-8"',
                "SOAPAction": f'"{CD_SERVICE}#Browse"',
            },
        )
        status, _, soap_body = fetch(request)
        require(status == 200, status)
        soap = ET.fromstring(soap_body)
        result = None
        for element in soap.iter():
            if local_name(element.tag) == "Result":
                result = element.text or ""
                break
        if not result:
            raise AssertionError("Browse response contains no DIDL-Lite Result")
        didl = ET.fromstring(result)
        return [
            node
            for node in didl
            if local_name(node.tag) in {"container", "item"}
        ]

    # The demo keeps videos in folders. Walk containers breadth-first like a
    # television folder browser would, capped to avoid unbounded test time.
    pending: list[tuple[str, int]] = [("0", 0)]
    root_objects = 0
    browsed = 0
    videos = []
    while pending and not videos:
        object_id, depth = pending.pop(0)
        objects = browse(object_id)
        browsed += 1
        if object_id == "0":
            root_objects = len(objects)
        for item in objects:
            if local_name(item.tag) == "container" and depth < 4:
                pending.append((item.attrib["id"], depth + 1))
                continue
            if local_name(item.tag) != "item":
                continue
            title = find_text(item, "title") or ""
            if not title.lower().endswith(".mp4"):
                continue
            resource = next(
                (child for child in item.iter() if local_name(child.tag) == "res"),
                None,
            )
            if resource is not None and resource.text:
                videos.append(
                    {
                        "title": title,
                        "url": resource.text,
                        "protocolInfo": resource.attrib.get("protocolInfo", ""),
                    }
                )
    if not videos:
        raise AssertionError(
            "no playable MP4 found within four folder levels; put a demo video in the shared folder first"
        )
    video = videos[0]
    media_request = urllib.request.Request(
        video["url"],
        headers={
            "Range": "bytes=0-99",
            "getcontentFeatures.dlna.org": "1",
            "transferMode.dlna.org": "Streaming",
        },
    )
    media_status, media_headers, media_body = fetch(media_request)
    require(media_status == 206, media_status)
    require(len(media_body) == 100, len(media_body))
    content_features = header(media_headers, "contentFeatures.dlna.org")
    require("DLNA.ORG_OP=01" in content_features, media_headers)
    summary = {
        "deviceDescription": location,
        "friendlyName": friendly,
        "udn": udn,
        "contentDirectoryControl": control_url,
        "rootObjects": root_objects,
        "containersBrowsed": browsed,
        "firstVideo": {key: video[key] for key in ("title", "url", "protocolInfo")},
        "rangeStatus": media_status,
        "rangeContentRange": header(media_headers, "Content-Range"),
        "rangeBytesRead": len(media_body),
        "dlnaContentFeatures": content_features,
    }
    print(json.dumps(summary, ensure_ascii=False, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
