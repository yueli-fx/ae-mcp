// aeDrawLine(comp, [120, 280], [840, 280], 0, 15, 6, [0.1, 0.8, 1]);
// Points are comp pixels. The stroke grows from frame first to frame last,
// then remains visible. RGB components are in [0,1].
function aeDrawLine(comp, from, to, first, last, width, rgb) {
    function number(n) { return typeof n === "number" && isFinite(n); }
    function point(p) {
        return p instanceof Array && p.length === 2 && number(p[0]) && number(p[1]);
    }
    function channel(n) { return number(n) && n >= 0 && n <= 1; }
    if (!(comp instanceof CompItem) || !point(from) || !point(to) ||
            (from[0] === to[0] && from[1] === to[1]) ||
            !number(first) || !number(last) || first % 1 || last % 1 ||
            first < 0 || last <= first || last * comp.frameDuration >= comp.duration - 0.000001 ||
            !number(width) || width <= 0 || !(rgb instanceof Array) || rgb.length !== 3 ||
            !channel(rgb[0]) || !channel(rgb[1]) || !channel(rgb[2])) {
        throw new Error("Check endpoints, frame range, stroke width and RGB color.");
    }
    var layer = comp.layers.addShape();
    layer.name = "Line reveal";
    var start = first * comp.frameDuration;
    layer.startTime = start;
    layer.inPoint = start;
    layer.outPoint = comp.duration;
    layer.transform.anchorPoint.setValue([0, 0]);
    layer.transform.position.setValue(from);
    var contents = layer.property("ADBE Root Vectors Group");
    var path = new Shape();
    path.closed = false;
    path.vertices = [[0, 0], [to[0] - from[0], to[1] - from[1]]];
    path.inTangents = [[0, 0], [0, 0]];
    path.outTangents = [[0, 0], [0, 0]];
    contents.addProperty("ADBE Vector Shape - Group").property("ADBE Vector Shape").setValue(path);
    // Adding to an indexed property group invalidates earlier property handles.
    var stroke = contents.addProperty("ADBE Vector Graphic - Stroke");
    stroke.property("ADBE Vector Stroke Color").setValue(rgb);
    stroke.property("ADBE Vector Stroke Width").setValue(width);
    var trim = contents.addProperty("ADBE Vector Filter - Trim");
    var end = trim.property("ADBE Vector Trim End");
    end.setValueAtTime(start, 0);
    end.setValueAtTime(last * comp.frameDuration, 100);
    var ease = [new KeyframeEase(0, 65)];
    end.setTemporalEaseAtKey(1, ease, ease);
    end.setTemporalEaseAtKey(2, ease, ease);
    return layer;
}
