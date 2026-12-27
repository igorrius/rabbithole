package syntax

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Blade has braces of its own, so here [-…-] is what only the old version has, and
// [+…+] only the new one.
func TestProtectionOfBlade(t *testing.T) {
	only := func(src, keep, drop string) string {
		for _, s := range []struct {
			mark string
			keep bool
		}{{keep, true}, {drop, false}} {
			for {
				from, rest, ok := strings.Cut(src, "["+s.mark)
				if !ok {
					break
				}
				in, to, _ := strings.Cut(rest, s.mark+"]")
				if !s.keep {
					in = ""
				}
				src = from + in + to
			}
		}
		return src
	}
	const form = "<form method=\"POST\" action=\"{{ route('orders.store') }}\">\n%\n  <input name=\"qty\">\n</form>"
	in := func(s string) string { return strings.Replace(form, "%", s, 1) }
	edit := `<a href="{{ route('orders.edit', $order) }}">Edit</a>`
	const other = "\n<form method=\"post\" action=\"/other\">\n  @csrf\n</form>"
	for _, tt := range []struct{ name, src, want string }{
		{"csrf", in("  [-@csrf-]"), "2 The form to route('orders.store') does not have @csrf any more"},
		{"csrf of one form of two", in("  [-@csrf-]") + other, "2 The form to route('orders.store') does not have @csrf any more"},
		{"csrf beside a new form", in("  [-@csrf-]") + "[+" + other + "+]", "2 The form to route('orders.store') does not have @csrf any more"},
		{"csrf in a comment", in("  [+{{-- +]@csrf[+ --}}+]"), "2 The form to route('orders.store') does not have @csrf any more"},
		{"csrf_field", in("  [-{{ csrf_field() }}-]"), "2 The form to route('orders.store') does not have @csrf any more"},
		{"csrf written in another way", in(`  [-@csrf-][+<input type="hidden" name="_token" value="{{ csrf_token() }}">+]`), ""},
		{"csrf of a form that only asks", strings.Replace(in("  [-@csrf-]"), "POST", "[-POST-][+GET+]", 1), ""},
		{"csrf of a form that a script sends", strings.Replace(in("  [-@csrf-]"), "<form", "<form[+ wire:submit=\"save\"+]", 1), ""},
		{"csrf of a form to another site", "<form method=post action=\"https://pay.example.com/\">\n[-@csrf-]\n</form>", ""},
		{"csrf has gone with its form", "<p>a</p>\n[-" + in("  @csrf") + "\n-]<p>b</p>", ""},
		{"arrow in the tag", "<form action=\"{{ route(\"a\", $a->b) }}\" method=\"post\">\n[-@csrf-]\n</form>", "2 The form to route(\"a\", $a->b) does not have @csrf any more"},
		{"csrf of the fields of a form", "[-@csrf\n-]<input name=\"qty\">", "1 a.blade.php does not have @csrf any more"},
		{"can", "[-@can('update', $order)\n-]" + edit + "[-\n@endcan-]", "1 a.blade.php does not ask @can('update', $order) any more, and what stood behind it is still there"},
		{"can on one line", "<b>a</b> [-@can('update', $order) -]" + edit + "[- @endcan-]", "1 a.blade.php does not ask @can('update', $order) any more, and what stood behind it is still there"},
		{"can around one of two", "@can('update', $order)\n" + edit + "\n@endcan\n<hr>\n[-@can('update', $order)\n-]" + edit + "[-\n@endcan-]", "5 a.blade.php does not ask @can('update', $order) any more, and what stood behind it is still there"},
		{"can with what it showed", "<b>a</b>\n[-@can('update', $order)\n" + edit + "\n@endcan\n-]<b>b</b>", ""},
		{"can and only a box is left", "[-@can('update', $order)\n-]<div class=\"a\">\n[-" + edit + "\n-]</div>[-\n@endcan-]", ""},
		{"another condition instead", "@[-can('update', $order)-][+if($editable)+]\n" + edit + "\n@end[-can-][+if+]", ""},
		{"condition of the project instead", "@[-can('update', $order)-][+manager+]\n" + edit + "\n@end[-can-][+manager+]", ""},
		{"conditions are one now", "[-@if($open)\n@can('update', $order)\n-][+@if($open && auth()->user()->can('update', $order))\n+]" + edit + "\n[-@endcan\n-]@endif", ""},
		{"can around more", "[+@can('update', $order)\n+]<h1>{{ $order->id }}</h1>\n[-@can('update', $order)\n-]" + edit + "\n@endcan", ""},
		{"else of can", "[-@can('update', $order)\n" + edit + "\n@else\n-]<p>Ask the owner</p>[-\n@endcan-]", ""},
		{"auth", "[-@auth\n-]<p>{{ $phone }}</p>[-\n@endauth-]", "1 a.blade.php does not ask @auth any more, and what stood behind it is still there"},
		{"guest is no protection", "[-@guest\n-]<p>{{ $phone }}</p>[-\n@endguest-]", ""},
		{"if that asks for a right", "[-@if (auth()->user()->isAdmin())\n-]" + edit + "[-\n@endif-]", "1 a.blade.php does not ask @if(auth()->user()->isAdmin()) any more, and what stood behind it is still there"},
		{"if that asks for no right", "[-@if (!$user->can('a'))\n-]" + edit + "[-\n@endif-]", ""},
		{"any other if", "[-@if ($orders->count())\n-]" + edit + "[-\n@endif-]", ""},
		{"escape", "<p>{{ $o->id }}</p>\n<p>{[-{-][+!!+] $order->note [-}-][+!!+]}</p>", "2 a.blade.php does not escape $order->note any more"},
		{"escape of one of two", "<b>{{ $title }}</b>\n<p>[-{{ $title }}-][+{!! $title !!}+]</p>", "2 a.blade.php does not escape $title any more"},
		{"escape with line breaks", "<p>[-{{ $o->note }}-][+{!! nl2br($o->note) !!}+]</p>", "1 a.blade.php does not escape $o->note any more"},
		{"escape within line breaks", "<p>[-{{ $o->note }}-][+{!! nl2br(e($o->note)) !!}+]</p>", ""},
		{"escape at the end of calls", "<p>[-{{ $o->texts->first()->title ?? '' }}-][+{!! $o->texts->first()->title !!}+]</p>", "1 a.blade.php does not escape $o->texts->first()->title any more"},
		{"cleaned", "<p>{!! [-clean($o->note)-][+$o->note+] !!}</p>", "1 a.blade.php does not escape $o->note any more"},
		{"shown less", "<p>{!! $title !!}</p>\n[-<b>{{ $title }}</b>\n-]<hr>", ""},
		{"markup of a call", "[-{{ $rows->links() }}-][+{!! $rows->links() !!}+]", ""},
		{"slot", "[-{{ $slot }}-][+{!! $slot !!}+]", ""},
		{"code", "@php\n  [-abort_unless($order->open, 403);-]\n  $a = 1;\n@endphp\n{{ $order->id }}", "2 a.blade.php does not check $order->open any more"},
		{"verbatim", "@verbatim\n<p>{{ [-a-][+b+] }} [-@auth-] {{ x }}</p>\n@endverbatim", ""},
		{"address and at sign", "[-@@auth-] a@auth.com {{ $x }}", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := lostIn(t, "a.blade.php", only(tt.src, "-", "+")+"\n", only(tt.src, "+", "-")+"\n"); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestMarksOfBlade(t *testing.T) {
	for _, tt := range []struct {
		name, src string
		want      []string
	}{
		{"debug", "<p>a</p>\n@dd($order)\n@dump($a, f(')'))\n{{ dump($a) }}\n@php\n  var_dump($a);\n@endphp", []string{"unused 2 dd()", "unused 3 dump()", "unused 4 dump()", "unused 6 var_dump()"}},
		{"debug in a comment", "{{-- @dd($order) --}}\n@@dd($order)\n@verbatim {{ dd($a) }} @endverbatim", nil},
		{"condition", "<p>a</p>\n@if(false)\n  <b>b</b>\n@endif\n{{-- until the shop opens --}}\n@if (false)\n@endif\n@if($a)\n@endif", []string{"unused 2 This condition is always false"}},
		{"secret", "@php\n  $password = 'hunter2hunter2';\n@endphp", []string{"hardcode 2 "}},
		{"code that leaves a loop", "@foreach($a as $b)\n@if($b)\n@php continue; @endphp\n@endif\n@php($c = f($b))\n@php f($c); @endphp\n@endforeach", nil},
		{"error in code", "@php\ntry { f(); } catch (\\Throwable $e) {}\n@endphp", []string{"errors 2 The error is caught and forgotten"}},
		{"nothing is closed", "@php\n f(\n{{ $a", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g, _ := For("a.blade.php")
			found, err := g.Findings("resources/views/a.blade.php", []byte(tt.src))
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range found {
				if f.Kind != "floating" {
					got = append(got, f.Kind+" "+strconv.Itoa(f.Line)+" "+f.Text)
				}
			}
			if !slices.EqualFunc(got, tt.want, strings.HasPrefix) {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}
