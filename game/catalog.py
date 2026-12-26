#!/usr/bin/env python3
"""Готовит program/catalog.json из выгрузки игры: python3 game/catalog.py выгрузка.json [прежний catalog.json]
Выгрузка: {"controls": [{id, kind, name, n, names}], "trains": [{id, name, has}]}. Правит английские и пустые названия."""
import json, re, sys

RU = {
    "A1": "Ход 1", "A2": "Ход 2", "A3": "Ход 3", "A5": "", "A6": "Тормоз 1", "A7": "красные фонари", "A8": "вентили замещения 1 и 2", "A9": "красные фонари",
    "A10": "управление мотор-компрессором", "A12": "аварийное закрытие дверей", "A13": "сигнализация дверей", "A14": "18 поездной провод",
    "A16": "закрытие дверей", "A17": "возврат РП", "A20": "цепи хода и тормоза, 20 поездной провод", "A21": "управление дверьми", "A22": "включение КК",
    "A23": "резервное включение мотор-компрессора", "A24": "заряд батареи", "A25": "ручное электрическое торможение", "A27": "включение ДИП и освещения",
    "A29": "радиооповещение", "A30": "питание двигателя реостатного контроллера", "A31": "открытие левых дверей", "A32": "открытие правых дверей",
    "A39": "аварийное управление", "A41": "торможение от АРС", "A42": "питание АРС 75 В", "A43": "питание АРС 12 В", "A44": "аварийное управление поездом",
    "A45": "АРС, поездной провод 10АЮ", "A46": "белые фары", "A47": "белые фары", "A50": "включение ДИП и освещения", "A51": "отключение ДИП и освещения",
    "A53": "питание КВЦ", "A62": "радиосвязь", "A63": "ИГЛА, БИС", "A64": "освещение кабины", "A65": "освещение салона", "A75": "отопление кабины",
    "A80": "питание двигателя переключателя положений",
}
FIX = {
    "HornSet": "Тифон", "VUToggle": "ВУ: выключатель управления", "KVT2Set": "КБ: кнопка бдительности", "R_ProgramToggle": "Программа информатора",
    "R_RadioToggle": "Радиоинформатор (встроенный)", "R_Program1Helper": "Программа 1 (помощник)", "R_Program2Helper": "Программа 2 (помощник)",
    "SNSet": "КСН: сигнализация неисправности", "VRPSet": "Возврат реле перегрузки", "KROToggle": "КРО: реверсор", "BattOnSet": "Включение батареи", "BattOffSet": "Отключение батареи",
    "PowerOnSet": "Включение питания", "PowerOffSet": "Отключение питания", "LOnSet": "Освещение салона: включить", "LOffSet": "Освещение салона: отключить",
    "SB15Set": "БПСН: включить", "SB16Set": "БПСН: отключить", "BPSToggle": "РЦ-БПС: блок противоскатывания", "BatteryToggle": "Батарея",
    "VUSToggle": "ВУС: усиленный свет фар", "VentToggle": "Вентиляция", "StartSet": "Пуск", "DoorBackSet": "Двери: назад",
}
GROUPS = (
    (r"BMCIS(\w+)", "Информатор"), (r"Sarmat(\w+)", "Информатор «Сармат»"), (r"INF_(\w+)", "Информатор"), (r"Last_(\w+)", "Конечная станция"),
    (r"Vityaz(\w+)", "Витязь"), (r"Mfdu(\w+)", "МФДУ"), (r"BUCIK(\w+)", "БУЦИК"), (r"Buik_(\w+)", "БУИК"), (r"BUT(\d+)", "Кнопочный блок"),
    (r"RVS_?(\w+)", "Радиостанция РВС"), (r"(?:1:)?IGLA(\w+)", "ИГЛА"), (r"KTSO_(\w+)", "КТС-О"), (r"ASPS_(\w+)", "АСПС"), (r"Speedometer(\w+)", "Скоростемер"),
    (r"Blinds(\d)", "Шторка"), (r"DoorManualBlock(\d)", "Ручная блокировка дверей"), (r"(\w+)Lightswitch", "Выключатель света"), (r"KK(\w+)", "Кондиционер кабины"),
    (r"Pmv(\w+)", "ПМВ"), (r"RouteNum(\w+)", "Номер маршрута"), (r"SalonLight(\w+)", "Освещение салона"),
)
WORDS = {
    "Up": "вверх", "Down": "вниз", "Left": "влево", "Right": "вправо", "Enter": "ввод", "Esc": "отмена", "Help": "справка", "Kontr": "контраст", "Next": "вперёд", "Prev": "назад",
    "Play": "пуск", "Stop": "стоп", "Return": "возврат", "Mode": "режим", "Restart": "перезапуск", "View": "просмотр", "Back": "назад", "Star": "звёздочка", "Hash": "решётка",
    "Asterisk": "звёздочка", "Grid": "решётка", "Tangenta": "тангента", "KV": "КВ", "UKV": "УКВ", "DNC": "ДНЦ", "DSP": "ДСП", "LIN": "линия", "LOC": "местная", "23": "клавиши 2 и 3",
    "1U": "клавиша 1 вверх", "1D": "клавиша 1 вниз", "2U": "клавиша 2 вверх", "2D": "клавиша 2 вниз", "Add": "теплее", "Reduce": "холоднее", "Intensity": "обдув", "Vent": "вентилятор",
    "FirstUp": "первая цифра больше", "FirstDown": "первая цифра меньше", "SecondUp": "вторая цифра больше", "SecondDown": "вторая цифра меньше",
    "Main": "главный", "Change": "переключение", "Entrance": "вход", "Chill": "комната отдыха", "Utility": "подсобка", "Control": "управление", "Meet": "переговорная", "Storage1": "кладовая 1",
    "Storage2": "кладовая 2", "Work": "рабочее место", "Work1": "рабочее место 1", "Work2": "рабочее место 2", "Lights": "освещение", "Cond": "кондиционер", "Freq": "частоты", "Rpdp": "РПДП",
    "AddressDoors": "адресное открытие дверей", "MicBtn": "микрофон", "MicLine": "микрофон, линия", "Path": "маршрут", "EMsg1": "экстренное сообщение 1", "EMsg2": "экстренное сообщение 2",
    "Ik": "ИК", "Asotp": "АСОТП", "Unused1": "свободная", "TV": "ТВ", "TV1": "ТВ1", "TV2": "ТВ2", "SOT": "СОТ", "PVU": "ПВУ", "UTV": "УТВ", "VO": "ВО", "Num": "номера", "Current": "ток",
    "P": "питание", "Cabin": "кабина", "Batteries": "от батареи", "Cargo": "багажный отсек", "Comm": "общее",
}
SINGLE = {
    "DIP_On": "ДИП и освещение: включить", "DIP_Off": "ДИП и освещение: отключить", "PowerReserve": "Резервное питание", "BatteryCharge": "Заряд батареи", "BattCharge": "Заряд батареи",
    "ChargeAKB": "Заряд батареи", "EmerPower": "Аварийное питание", "EmerLDOp": "Аварийное открытие левых дверей", "EmerRDOp": "Аварийное открытие правых дверей", "DoorReleaseLeft": "Отпирание левых дверей",
    "DoorReleaseRight": "Отпирание правых дверей", "PanelLamp": "Лампа пульта", "PLights": "Подсветка пульта", "GLights": "Подсветка приборов", "AppLights": "Освещение аппаратного отсека",
    "AppLights2": "Освещение аппаратного отсека 2", "AppVent": "Вентиляция аппаратного отсека", "ALSDecoder": "Дешифратор АЛС", "NightStay": "Ночной отстой", "Progrev": "Прогрев", "UnBlockDoor": "Разблокировка дверей",
    "SalonConditioner": "Кондиционер салона", "Channel": "Канал", "ChangeRoute": "Смена маршрута", "StartProgram": "Пуск программы", "Direction": "Направление", "WIFI": "Wi-Fi", "HornC": "Тифон",
    "OHMirror": "Обогрев зеркал", "OHSteklo": "Обогрев стекла", "L_Emer": "Аварийное освещение", "AB": "АБ", "ABSD": "АБСД", "ABESD": "АБЭСД", "DoorCrane2": "Кран дверей 2", "RearRedlights": "Задние красные фонари",
    "ValveWaterReturn": "Вентиль возврата воды", "TorecDoors": "Торцевые двери", "PVK": "ПВК", "KRTD": "КРТД", "VN": "ВН", "VIS": "ВИС", "RTE": "РТЕ", "TPT": "ТПТ", "TVP": "ТВП", "AKBOSN": "Батарея: основная", "AKBRES": "Батарея: резервная",
}
HANDLES = [
    {"id": "KV", "name": "Контроллер машиниста", "kind": "handle", "n": 7, "names": ["Т2", "Т1А", "Т1", "0", "Х1", "Х2", "Х3"]},
    {"id": "REV", "name": "Реверсор", "kind": "handle", "n": 3, "names": ["назад", "0", "вперёд"]},
    {"id": "CRANE", "name": "Кран машиниста", "kind": "handle", "n": 6, "names": ["", "1", "2", "3", "4", "5"]},
]

def bare(i):
    return re.sub(r"(Toggle|Set)$", "", i)

def cyr(s):  # the letters of the breakers are Russian ones
    return s.translate(str.maketrans("ABCEHKMOPTX", "АВСЕНКМОРТХ"))

def name(c, known):
    i, n = c["id"], (c.get("name") or "").strip()
    b = bare(i)
    if i in FIX:
        return FIX[i]
    if re.fullmatch(r"A\d+", b):
        t = RU.get(b)
        if t is None and re.search("[а-яё]", n):
            t = re.sub(r"^[AА]\d+\s*", "", n)
        return cyr(b) + (": " + t[0].lower() + t[1:] if t and not t[:2].isupper() else ": " + t if t else "")
    if n and n != i and re.search("[а-яёА-ЯЁ]", n):
        return re.sub(r"\s+", " ", n)
    for pat, t in ((r"Vityaz(\d)", "Витязь: {}"), (r"CAMS(\d+)", "Камеры: клавиша {}"), (r"PAM(\d)", "ПА-М: {}"), (r"IGLA(\d)", "ИГЛА: клавиша {}")):
        m = re.fullmatch(pat, b)
        if m:
            return t.format(m[1])
    for pat, title in GROUPS:
        m = re.fullmatch(pat, b)
        if m:
            k = m[1]
            return title + ": " + WORDS.get(k, "клавиша " + k if re.fullmatch(r"F?\d+", k) else k)
    if b in SINGLE:
        return SINGLE[b]
    m = re.fullmatch(r"(.+?)[kK]", b)
    if m and i.endswith("Toggle"):
        for s in ("Toggle", "Set"):
            if m[1] + s in known:
                return "Крышка: " + known[m[1] + s]
    m = re.fullmatch(r"(KU|V|VU|SA|SB|SFV|SF|KRRH|AK|TVZ|K)(\d+)(F\d+)?", b)
    if m:  # breakers and switches keep the number written on the panel
        t = {"SF": "Автомат SF", "SFV": "Автомат SFV", "SA": "Переключатель SA", "SB": "Кнопка SB"}.get(m[1], cyr(m[1]))
        return t + m[2] + (m[3] or "")
    m = re.fullmatch(r"(\d+F\d+)", b)
    return "Автомат " + b if m else b

src = json.load(open(sys.argv[1]))
old = {c["id"]: c for c in src["controls"]}
kv = {i: name(c, {}) for i, c in old.items()}
out, place = list(HANDLES), {}
for k, c in enumerate(src["controls"]):
    if c["id"] in ("KV", "REV", "CRANE", "KRU"):
        continue
    place[k] = len(out)
    x = {"id": c["id"], "name": name(c, kv), "kind": c["kind"]}
    if c.get("n"):
        x["n"] = c["n"]
        x["names"] = (["0"] + [str(v) for v in c.get("names") or []] + [str(v) for v in range(1, 40)][len(c.get("names") or []):])[:c["n"]]
    out.append(x)
trains = []
for t in src["trains"]:
    cab = "промежуточн" not in t["name"] and "прицепн" not in t["name"] and "моторный" not in t["name"]
    if cab:
        trains.append({"id": t["id"], "name": re.sub(r" \((головной|головной, SS)\)$", "", t["name"]), "has": [0, 1, 2] + sorted(place[k] for k in t["has"] if k in place)})
crc = {}
HASH = 91
def h(s):
    c = 7  # the same as Telemetry.Hash
    for b in s.encode():
        c = (c * HASH + b) % 65521
    return c
for c in out:
    crc.setdefault(h(c["id"]), []).append(c["id"])
print(len(out), "органов,", len(trains), "составов, совпали коды:", [v for v in crc.values() if len(v) > 1], file=sys.stderr)
print("без русского названия:", ", ".join(c["name"] for c in out if not re.search("[а-яёА-ЯЁ]", c["name"])), file=sys.stderr)
json.dump({"controls": out, "trains": trains}, sys.stdout, ensure_ascii=False, separators=(",", ":"))
