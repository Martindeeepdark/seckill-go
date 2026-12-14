"""Run against the local Compose wallet and Mailpit only. Uses one unit of stock."""
import json
import re
import time
import uuid
from urllib.request import urlopen

from playwright.sync_api import sync_playwright

origin = "http://127.0.0.1:8080"
email = f"{uuid.uuid4().hex}@example.test"


def inbox(path):
    with urlopen("http://127.0.0.1:8025/api/v1/" + path, timeout=3) as response:
        return json.load(response)


def get_code():
    for _ in range(30):
        for message in inbox("messages")["messages"]:
            if any(addr["Address"] == email for addr in message["To"]):
                body = inbox("message/" + message["ID"])["Text"]
                return re.search(r"\b[0-9]{6}\b", body)[0]
        time.sleep(0.25)
    raise RuntimeError("Mailpit did not receive a code")


with sync_playwright() as pw:
    browser = pw.chromium.launch()
    page = browser.new_page(viewport={"width": 390, "height": 844})
    page.set_default_timeout(15000)
    api = page.context.request
    if api.get(origin + "/api/session").json()["driver"] != "wallet":
        raise RuntimeError("Expected the local wallet")
    page.goto(origin)
    page.locator(".buy").first.click()
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    page.fill("input[name=email]", email)
    page.click("#send")
    code = get_code()
    page.fill("input[name=code]", code)
    with page.expect_response("**/pay/prepay") as response:
        page.click("#verify .primary")
    payment = response.value.json()["data"]
    with page.expect_response("**/pay/confirm") as confirmation:
        page.get_by_text(re.compile("确认支付 ¥")).click()
    page.get_by_text("支付成功").wait_for()
    no = payment["orderNo"]
    headers = {"Origin": origin, "X-Store-Action": "1"}
    payload = {"orderNo": no, "prepayId": payment["prepayId"]}
    for _ in range(2):
        replay = api.post(origin + "/api/pay/confirm", data=payload, headers=headers)
        assert replay.status == 200
        assert replay.json()["accepted"] and confirmation.value.json()["accepted"]
    assert api.post(origin + "/api/pay/notify/mock", data=payload, headers=headers).status == 404
    assert api.post(origin + "/api/session/verify", data={"email": email, "code": code}, headers=headers).status == 401
    page.click("#close")
    page.click("#orders")
    page.get_by_text("已支付").first.wait_for()
    page.click("#close")
    page.click("#account")
    page.locator("#account", has_text="登录").wait_for()
    assert api.get(origin + "/api/orders/" + no, headers={"X-User-Id": "1234"}).status == 401
    browser.close()
    print("Checkout passed", no)
