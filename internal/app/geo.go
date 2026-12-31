package app

import (
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Upazila is an upazila, or a thana inside a large city.
type Upazila struct {
	ID       int64
	En, Bn   string
	Lat, Lon float64
}

// District is one of the 64 districts with its upazilas.
type District struct {
	ID       int64
	En, Bn   string
	Lat, Lon float64
	Upazilas []Upazila
}

// The table is typed in by hand and works without a network. A point is the approximate
// centre of a place, good enough to rank who is nearer, not to give directions.
// One line per district: name|Bangla|lat|lon: then its upazilas in the same form, separated by semicolons.
// New places go to the end of a line, because the position is part of the stored id.
const places = `
Dhaka|ঢাকা|23.78|90.40:Savar|সাভার|23.85|90.26;Dhamrai|ধামরাই|23.92|90.21;Keraniganj|কেরানীগঞ্জ|23.69|90.35;Nawabganj|নবাবগঞ্জ|23.66|90.16;Dohar|দোহার|23.59|90.13;Mirpur|মিরপুর|23.81|90.37;Dhanmondi|ধানমন্ডি|23.75|90.38;Uttara|উত্তরা|23.87|90.40;Gulshan|গুলশান|23.79|90.41;Motijheel|মতিঝিল|23.73|90.42;Mohammadpur|মোহাম্মদপুর|23.76|90.36;Tejgaon|তেজগাঁও|23.76|90.39;Jatrabari|যাত্রাবাড়ী|23.71|90.43;Lalbagh|লালবাগ|23.72|90.39;Ramna|রমনা|23.74|90.40;Badda|বাড্ডা|23.78|90.43;Khilgaon|খিলগাঁও|23.75|90.43;Shahbagh|শাহবাগ|23.74|90.39
Gazipur|গাজীপুর|24.00|90.42:Gazipur Sadar|গাজীপুর সদর|24.00|90.42;Kaliakair|কালিয়াকৈর|24.07|90.22;Kaliganj|কালীগঞ্জ|23.92|90.57;Kapasia|কাপাসিয়া|24.11|90.57;Sreepur|শ্রীপুর|24.20|90.47;Tongi|টঙ্গী|23.89|90.40
Narayanganj|নারায়ণগঞ্জ|23.62|90.50:Narayanganj Sadar|নারায়ণগঞ্জ সদর|23.62|90.50;Bandar|বন্দর|23.62|90.53;Araihazar|আড়াইহাজার|23.79|90.65;Rupganj|রূপগঞ্জ|23.79|90.52;Sonargaon|সোনারগাঁও|23.65|90.61
Narsingdi|নরসিংদী|23.92|90.72:Narsingdi Sadar|নরসিংদী সদর|23.92|90.72;Belabo|বেলাবো|24.09|90.84;Monohardi|মনোহরদী|24.13|90.70;Palash|পলাশ|23.99|90.64;Raipura|রায়পুরা|23.97|90.88;Shibpur|শিবপুর|24.04|90.74
Munshiganj|মুন্সীগঞ্জ|23.55|90.53:Munshiganj Sadar|মুন্সীগঞ্জ সদর|23.55|90.53;Gazaria|গজারিয়া|23.54|90.61;Lohajang|লৌহজং|23.47|90.34;Sirajdikhan|সিরাজদিখান|23.59|90.38;Sreenagar|শ্রীনগর|23.54|90.29;Tongibari|টংগীবাড়ি|23.51|90.46
Manikganj|মানিকগঞ্জ|23.86|90.00:Manikganj Sadar|মানিকগঞ্জ সদর|23.86|90.00;Singair|সিংগাইর|23.81|90.15;Saturia|সাটুরিয়া|23.97|90.03;Ghior|ঘিওর|23.89|89.88;Harirampur|হরিরামপুর|23.73|89.97;Shibalaya|শিবালয়|23.84|89.80;Daulatpur|দৌলতপুর|23.96|89.84
Tangail|টাঙ্গাইল|24.25|89.92:Tangail Sadar|টাঙ্গাইল সদর|24.25|89.92;Basail|বাসাইল|24.22|90.05;Bhuapur|ভূঞাপুর|24.46|89.87;Delduar|দেলদুয়ার|24.14|89.97;Dhanbari|ধনবাড়ী|24.68|89.96;Ghatail|ঘাটাইল|24.48|89.98;Gopalpur|গোপালপুর|24.56|89.92;Kalihati|কালিহাতী|24.38|90.00;Madhupur|মধুপুর|24.62|90.03;Mirzapur|মির্জাপুর|24.10|90.10;Nagarpur|নাগরপুর|24.05|89.88;Sakhipur|সখীপুর|24.32|90.17
Kishoreganj|কিশোরগঞ্জ|24.43|90.78:Kishoreganj Sadar|কিশোরগঞ্জ সদর|24.43|90.78;Austagram|অষ্টগ্রাম|24.28|91.11;Bajitpur|বাজিতপুর|24.22|90.95;Bhairab|ভৈরব|24.05|90.98;Hossainpur|হোসেনপুর|24.42|90.65;Itna|ইটনা|24.53|91.09;Karimganj|করিমগঞ্জ|24.46|90.88;Katiadi|কটিয়াদী|24.25|90.79;Kuliarchar|কুলিয়ারচর|24.16|90.89;Mithamain|মিঠামইন|24.43|91.05;Nikli|নিকলী|24.33|90.94;Pakundia|পাকুন্দিয়া|24.33|90.68;Tarail|তাড়াইল|24.55|90.88
Faridpur|ফরিদপুর|23.61|89.84:Faridpur Sadar|ফরিদপুর সদর|23.61|89.84;Alfadanga|আলফাডাঙ্গা|23.29|89.71;Bhanga|ভাঙ্গা|23.38|89.98;Boalmari|বোয়ালমারী|23.39|89.68;Charbhadrasan|চরভদ্রাসন|23.58|90.06;Madhukhali|মধুখালী|23.54|89.63;Nagarkanda|নগরকান্দা|23.42|89.89;Sadarpur|সদরপুর|23.47|90.03;Saltha|সালথা|23.42|89.80
Gopalganj|গোপালগঞ্জ|23.01|89.83:Gopalganj Sadar|গোপালগঞ্জ সদর|23.01|89.83;Kashiani|কাশিয়ানী|23.22|89.70;Kotalipara|কোটালীপাড়া|22.98|89.99;Muksudpur|মুকসুদপুর|23.32|89.86;Tungipara|টুঙ্গিপাড়া|22.90|89.88
Madaripur|মাদারীপুর|23.17|90.19:Madaripur Sadar|মাদারীপুর সদর|23.17|90.19;Kalkini|কালকিনি|23.07|90.23;Rajoir|রাজৈর|23.20|90.04;Shibchar|শিবচর|23.35|90.16;Dasar|ডাসার|23.07|90.12
Shariatpur|শরীয়তপুর|23.21|90.35:Shariatpur Sadar|শরীয়তপুর সদর|23.21|90.35;Bhedarganj|ভেদরগঞ্জ|23.20|90.46;Damudya|ডামুড্যা|23.15|90.42;Gosairhat|গোসাইরহাট|23.08|90.43;Naria|নড়িয়া|23.31|90.41;Zanjira|জাজিরা|23.35|90.31
Rajbari|রাজবাড়ী|23.76|89.65:Rajbari Sadar|রাজবাড়ী সদর|23.76|89.65;Baliakandi|বালিয়াকান্দি|23.63|89.55;Goalanda|গোয়ালন্দ|23.73|89.76;Pangsha|পাংশা|23.79|89.42;Kalukhali|কালুখালী|23.77|89.50
Mymensingh|ময়মনসিংহ|24.75|90.41:Mymensingh Sadar|ময়মনসিংহ সদর|24.75|90.41;Bhaluka|ভালুকা|24.41|90.39;Dhobaura|ধোবাউড়া|25.09|90.53;Fulbaria|ফুলবাড়িয়া|24.64|90.27;Gaffargaon|গফরগাঁও|24.43|90.55;Gauripur|গৌরীপুর|24.76|90.57;Haluaghat|হালুয়াঘাট|25.13|90.35;Ishwarganj|ঈশ্বরগঞ্জ|24.69|90.60;Muktagachha|মুক্তাগাছা|24.77|90.26;Nandail|নান্দাইল|24.57|90.68;Phulpur|ফুলপুর|24.95|90.35;Trishal|ত্রিশাল|24.58|90.39;Tarakanda|তারাকান্দা|24.88|90.40
Jamalpur|জামালপুর|24.92|89.95:Jamalpur Sadar|জামালপুর সদর|24.92|89.95;Bakshiganj|বকশীগঞ্জ|25.21|89.87;Dewanganj|দেওয়ানগঞ্জ|25.15|89.77;Islampur|ইসলামপুর|25.08|89.79;Madarganj|মাদারগঞ্জ|24.89|89.74;Melandaha|মেলান্দহ|24.97|89.83;Sarishabari|সরিষাবাড়ী|24.75|89.83
Netrokona|নেত্রকোণা|24.88|90.73:Netrokona Sadar|নেত্রকোণা সদর|24.88|90.73;Atpara|আটপাড়া|24.81|90.87;Barhatta|বারহাট্টা|24.90|90.88;Durgapur|দুর্গাপুর|25.12|90.69;Kalmakanda|কলমাকান্দা|25.08|90.89;Kendua|কেন্দুয়া|24.65|90.84;Khaliajuri|খালিয়াজুরী|24.70|91.11;Madan|মদন|24.72|90.96;Mohanganj|মোহনগঞ্জ|24.87|90.97;Purbadhala|পূর্বধলা|24.93|90.60
Sherpur|শেরপুর|25.02|90.02:Sherpur Sadar|শেরপুর সদর|25.02|90.02;Jhenaigati|ঝিনাইগাতী|25.18|90.07;Nakla|নকলা|24.98|90.19;Nalitabari|নালিতাবাড়ী|25.09|90.20;Sreebardi|শ্রীবরদী|25.16|89.91
Chattogram|চট্টগ্রাম|22.35|91.82:Kotwali|কোতোয়ালী|22.34|91.83;Panchlaish|পাঁচলাইশ|22.37|91.83;Halishahar|হালিশহর|22.33|91.78;Double Mooring|ডবলমুরিং|22.33|91.81;Hathazari|হাটহাজারী|22.51|91.81;Patiya|পটিয়া|22.30|91.98;Sitakunda|সীতাকুণ্ড|22.62|91.66;Mirsharai|মীরসরাই|22.78|91.57;Raozan|রাউজান|22.53|91.92;Rangunia|রাঙ্গুনিয়া|22.47|92.09;Fatikchhari|ফটিকছড়ি|22.69|91.79;Boalkhali|বোয়ালখালী|22.38|91.92;Anwara|আনোয়ারা|22.21|91.90;Chandanaish|চন্দনাইশ|22.21|92.01;Satkania|সাতকানিয়া|22.08|92.06;Lohagara|লোহাগাড়া|22.01|92.10;Banshkhali|বাঁশখালী|22.02|91.95;Sandwip|সন্দ্বীপ|22.49|91.44;Karnaphuli|কর্ণফুলী|22.28|91.87
Cox's Bazar|কক্সবাজার|21.44|92.00:Cox's Bazar Sadar|কক্সবাজার সদর|21.44|92.00;Chakaria|চকরিয়া|21.76|92.08;Kutubdia|কুতুবদিয়া|21.82|91.86;Maheshkhali|মহেশখালী|21.55|91.95;Ramu|রামু|21.43|92.10;Teknaf|টেকনাফ|20.86|92.30;Ukhia|উখিয়া|21.28|92.10;Pekua|পেকুয়া|21.82|91.97;Eidgaon|ঈদগাঁও|21.55|92.07
Cumilla|কুমিল্লা|23.46|91.18:Adarsha Sadar|আদর্শ সদর|23.46|91.18;Barura|বরুড়া|23.37|91.06;Brahmanpara|ব্রাহ্মণপাড়া|23.62|91.11;Burichang|বুড়িচং|23.55|91.13;Chandina|চান্দিনা|23.48|91.00;Chauddagram|চৌদ্দগ্রাম|23.22|91.31;Daudkandi|দাউদকান্দি|23.53|90.72;Debidwar|দেবিদ্বার|23.60|90.99;Homna|হোমনা|23.68|90.79;Laksam|লাকসাম|23.24|91.12;Muradnagar|মুরাদনগর|23.64|90.93;Nangalkot|নাঙ্গলকোট|23.17|91.20;Meghna|মেঘনা|23.62|90.68;Monohorgonj|মনোহরগঞ্জ|23.15|91.05;Titas|তিতাস|23.58|90.80;Sadar Dakshin|সদর দক্ষিণ|23.38|91.18;Lalmai|লালমাই|23.33|91.13
Brahmanbaria|ব্রাহ্মণবাড়িয়া|23.96|91.11:Brahmanbaria Sadar|ব্রাহ্মণবাড়িয়া সদর|23.96|91.11;Akhaura|আখাউড়া|23.87|91.21;Ashuganj|আশুগঞ্জ|24.04|91.01;Bancharampur|বাঞ্ছারামপুর|23.77|90.81;Kasba|কসবা|23.74|91.15;Nabinagar|নবীনগর|23.89|90.97;Nasirnagar|নাসিরনগর|24.19|91.20;Sarail|সরাইল|24.07|91.11;Bijoynagar|বিজয়নগর|24.00|91.27
Chandpur|চাঁদপুর|23.23|90.66:Chandpur Sadar|চাঁদপুর সদর|23.23|90.66;Faridganj|ফরিদগঞ্জ|23.13|90.74;Haimchar|হাইমচর|23.07|90.65;Haziganj|হাজীগঞ্জ|23.25|90.85;Kachua|কচুয়া|23.35|90.89;Matlab Dakshin|মতলব দক্ষিণ|23.35|90.71;Matlab Uttar|মতলব উত্তর|23.42|90.65;Shahrasti|শাহরাস্তি|23.23|90.95
Feni|ফেনী|23.02|91.40:Feni Sadar|ফেনী সদর|23.02|91.40;Chhagalnaiya|ছাগলনাইয়া|23.04|91.52;Daganbhuiyan|দাগনভূঞা|22.91|91.32;Parshuram|পরশুরাম|23.21|91.44;Sonagazi|সোনাগাজী|22.85|91.39;Fulgazi|ফুলগাজী|23.13|91.44
Noakhali|নোয়াখালী|22.83|91.10:Noakhali Sadar|নোয়াখালী সদর|22.83|91.10;Begumganj|বেগমগঞ্জ|22.94|91.10;Chatkhil|চাটখিল|23.05|90.96;Companiganj|কোম্পানীগঞ্জ|22.87|91.28;Hatiya|হাতিয়া|22.28|91.10;Senbagh|সেনবাগ|22.98|91.23;Sonaimuri|সোনাইমুড়ী|23.03|91.10;Subarnachar|সুবর্ণচর|22.66|91.15;Kabirhat|কবিরহাট|22.85|91.20
Lakshmipur|লক্ষ্মীপুর|22.94|90.83:Lakshmipur Sadar|লক্ষ্মীপুর সদর|22.94|90.83;Raipur|রায়পুর|23.04|90.77;Ramganj|রামগঞ্জ|23.10|90.85;Ramgati|রামগতি|22.61|90.99;Kamalnagar|কমলনগর|22.72|90.90
Khagrachhari|খাগড়াছড়ি|23.11|91.98:Khagrachhari Sadar|খাগড়াছড়ি সদর|23.11|91.98;Dighinala|দীঘিনালা|23.25|92.06;Lakshmichhari|লক্ষ্মীছড়ি|22.78|91.90;Mahalchhari|মহালছড়ি|22.92|92.02;Manikchhari|মানিকছড়ি|22.84|91.84;Matiranga|মাটিরাঙ্গা|23.05|91.88;Panchhari|পানছড়ি|23.29|91.90;Ramgarh|রামগড়|22.97|91.70;Guimara|গুইমারা|22.98|91.88
Rangamati|রাঙ্গামাটি|22.65|92.18:Rangamati Sadar|রাঙ্গামাটি সদর|22.65|92.18;Baghaichhari|বাঘাইছড়ি|23.22|92.18;Barkal|বরকল|22.73|92.36;Belaichhari|বিলাইছড়ি|22.48|92.33;Juraichhari|জুরাছড়ি|22.66|92.38;Kaptai|কাপ্তাই|22.50|92.22;Kawkhali|কাউখালী|22.54|92.00;Langadu|লংগদু|23.03|92.20;Naniarchar|নানিয়ারচর|22.86|92.11;Rajasthali|রাজস্থলী|22.38|92.23
Bandarban|বান্দরবান|22.20|92.22:Bandarban Sadar|বান্দরবান সদর|22.20|92.22;Alikadam|আলীকদম|21.65|92.31;Lama|লামা|21.78|92.20;Naikhongchhari|নাইক্ষ্যংছড়ি|21.42|92.18;Rowangchhari|রোয়াংছড়ি|22.17|92.34;Ruma|রুমা|22.05|92.41;Thanchi|থানচি|21.79|92.43
Rajshahi|রাজশাহী|24.37|88.60:Boalia|বোয়ালিয়া|24.37|88.60;Bagha|বাঘা|24.19|88.83;Bagmara|বাগমারা|24.57|88.82;Charghat|চারঘাট|24.28|88.77;Durgapur|দুর্গাপুর|24.46|88.77;Godagari|গোদাগাড়ী|24.47|88.33;Mohanpur|মোহনপুর|24.56|88.65;Paba|পবা|24.44|88.62;Puthia|পুঠিয়া|24.37|88.84;Tanore|তানোর|24.60|88.57
Bogura|বগুড়া|24.85|89.37:Bogura Sadar|বগুড়া সদর|24.85|89.37;Adamdighi|আদমদীঘি|24.81|89.03;Dhunat|ধুনট|24.68|89.54;Dhupchanchia|দুপচাঁচিয়া|24.87|89.17;Gabtali|গাবতলী|24.88|89.45;Kahaloo|কাহালু|24.84|89.27;Nandigram|নন্দীগ্রাম|24.67|89.25;Sariakandi|সারিয়াকান্দি|24.89|89.57;Shajahanpur|শাজাহানপুর|24.77|89.38;Sherpur|শেরপুর|24.67|89.42;Shibganj|শিবগঞ্জ|25.00|89.32;Sonatala|সোনাতলা|25.02|89.50
Pabna|পাবনা|24.00|89.24:Pabna Sadar|পাবনা সদর|24.00|89.24;Atgharia|আটঘরিয়া|24.12|89.27;Bera|বেড়া|24.07|89.63;Bhangura|ভাঙ্গুড়া|24.22|89.39;Chatmohar|চাটমোহর|24.22|89.29;Faridpur|ফরিদপুর|24.16|89.45;Ishwardi|ঈশ্বরদী|24.13|89.07;Santhia|সাঁথিয়া|24.06|89.53;Sujanagar|সুজানগর|23.91|89.43
Sirajganj|সিরাজগঞ্জ|24.45|89.71:Sirajganj Sadar|সিরাজগঞ্জ সদর|24.45|89.71;Belkuchi|বেলকুচি|24.30|89.70;Chauhali|চৌহালি|24.17|89.77;Kamarkhanda|কামারখন্দ|24.37|89.65;Kazipur|কাজীপুর|24.64|89.65;Raiganj|রায়গঞ্জ|24.50|89.52;Shahjadpur|শাহজাদপুর|24.17|89.59;Tarash|তাড়াশ|24.43|89.37;Ullahpara|উল্লাপাড়া|24.31|89.57
Naogaon|নওগাঁ|24.80|88.94:Naogaon Sadar|নওগাঁ সদর|24.80|88.94;Atrai|আত্রাই|24.61|88.97;Badalgachhi|বদলগাছী|24.97|88.91;Dhamoirhat|ধামইরহাট|25.15|88.85;Manda|মান্দা|24.77|88.68;Mahadebpur|মহাদেবপুর|24.92|88.74;Niamatpur|নিয়ামতপুর|24.83|88.57;Patnitala|পত্নীতলা|25.05|88.74;Porsha|পোরশা|25.02|88.49;Raninagar|রাণীনগর|24.73|88.98;Sapahar|সাপাহার|25.12|88.58
Natore|নাটোর|24.41|88.98:Natore Sadar|নাটোর সদর|24.41|88.98;Bagatipara|বাগাতিপাড়া|24.32|88.94;Baraigram|বড়াইগ্রাম|24.31|89.17;Gurudaspur|গুরুদাসপুর|24.38|89.25;Lalpur|লালপুর|24.18|88.97;Singra|সিংড়া|24.50|89.15;Naldanga|নলডাঙ্গা|24.51|88.95
Chapainawabganj|চাঁপাইনবাবগঞ্জ|24.60|88.27:Nawabganj Sadar|নবাবগঞ্জ সদর|24.60|88.27;Bholahat|ভোলাহাট|24.93|88.20;Gomastapur|গোমস্তাপুর|24.78|88.28;Nachole|নাচোল|24.74|88.42;Shibganj|শিবগঞ্জ|24.68|88.16
Joypurhat|জয়পুরহাট|25.10|89.02:Joypurhat Sadar|জয়পুরহাট সদর|25.10|89.02;Akkelpur|আক্কেলপুর|24.97|89.02;Kalai|কালাই|25.07|89.20;Khetlal|ক্ষেতলাল|25.02|89.13;Panchbibi|পাঁচবিবি|25.19|89.02
Khulna|খুলনা|22.82|89.55:Khulna Sadar|খুলনা সদর|22.82|89.56;Sonadanga|সোনাডাঙ্গা|22.82|89.55;Khalishpur|খালিশপুর|22.85|89.54;Batiaghata|বটিয়াঘাটা|22.74|89.52;Dacope|দাকোপ|22.57|89.51;Dumuria|ডুমুরিয়া|22.81|89.43;Dighalia|দিঘলিয়া|22.90|89.54;Koyra|কয়রা|22.34|89.30;Paikgachha|পাইকগাছা|22.59|89.34;Phultala|ফুলতলা|22.97|89.46;Rupsa|রূপসা|22.83|89.65;Terokhada|তেরখাদা|22.94|89.67
Bagerhat|বাগেরহাট|22.66|89.79:Bagerhat Sadar|বাগেরহাট সদর|22.66|89.79;Chitalmari|চিতলমারী|22.78|89.87;Fakirhat|ফকিরহাট|22.78|89.71;Kachua|কচুয়া|22.65|89.88;Mollahat|মোল্লাহাট|22.94|89.72;Mongla|মোংলা|22.47|89.61;Morrelganj|মোরেলগঞ্জ|22.46|89.86;Rampal|রামপাল|22.57|89.66;Sarankhola|শরণখোলা|22.31|89.79
Satkhira|সাতক্ষীরা|22.72|89.07:Satkhira Sadar|সাতক্ষীরা সদর|22.72|89.07;Assasuni|আশাশুনি|22.55|89.17;Debhata|দেবহাটা|22.57|88.97;Kalaroa|কলারোয়া|22.88|89.04;Kaliganj|কালীগঞ্জ|22.45|89.04;Shyamnagar|শ্যামনগর|22.33|89.10;Tala|তালা|22.75|89.25
Jashore|যশোর|23.17|89.21:Jashore Sadar|যশোর সদর|23.17|89.21;Abhaynagar|অভয়নগর|23.02|89.43;Bagherpara|বাঘারপাড়া|23.22|89.35;Chaugachha|চৌগাছা|23.27|89.03;Jhikargachha|ঝিকরগাছা|23.10|89.10;Keshabpur|কেশবপুর|22.91|89.22;Manirampur|মণিরামপুর|23.02|89.23;Sharsha|শার্শা|23.08|88.88
Jhenaidah|ঝিনাইদহ|23.54|89.17:Jhenaidah Sadar|ঝিনাইদহ সদর|23.54|89.17;Harinakunda|হরিণাকুন্ডু|23.65|89.04;Kaliganj|কালীগঞ্জ|23.41|89.13;Kotchandpur|কোটচাঁদপুর|23.41|89.01;Maheshpur|মহেশপুর|23.36|88.91;Shailkupa|শৈলকূপা|23.69|89.24
Magura|মাগুরা|23.49|89.42:Magura Sadar|মাগুরা সদর|23.49|89.42;Mohammadpur|মহম্মদপুর|23.40|89.60;Shalikha|শালিখা|23.31|89.38;Sreepur|শ্রীপুর|23.60|89.39
Narail|নড়াইল|23.17|89.50:Narail Sadar|নড়াইল সদর|23.17|89.50;Kalia|কালিয়া|23.04|89.63;Lohagara|লোহাগড়া|23.19|89.65
Kushtia|কুষ্টিয়া|23.90|89.12:Kushtia Sadar|কুষ্টিয়া সদর|23.90|89.12;Bheramara|ভেড়ামারা|24.02|88.99;Daulatpur|দৌলতপুর|24.00|88.87;Khoksa|খোকসা|23.80|89.28;Kumarkhali|কুমারখালী|23.86|89.24;Mirpur|মিরপুর|23.94|89.00
Chuadanga|চুয়াডাঙ্গা|23.64|88.85:Chuadanga Sadar|চুয়াডাঙ্গা সদর|23.64|88.85;Alamdanga|আলমডাঙ্গা|23.76|88.95;Damurhuda|দামুড়হুদা|23.60|88.78;Jibannagar|জীবননগর|23.42|88.82
Meherpur|মেহেরপুর|23.77|88.63:Meherpur Sadar|মেহেরপুর সদর|23.77|88.63;Gangni|গাংনী|23.82|88.75;Mujibnagar|মুজিবনগর|23.65|88.60
Barishal|বরিশাল|22.70|90.37:Barishal Sadar|বরিশাল সদর|22.70|90.37;Agailjhara|আগৈলঝাড়া|22.97|90.15;Babuganj|বাবুগঞ্জ|22.83|90.32;Bakerganj|বাকেরগঞ্জ|22.55|90.34;Banaripara|বানারীপাড়া|22.78|90.16;Gaurnadi|গৌরনদী|22.97|90.23;Hizla|হিজলা|22.92|90.50;Mehendiganj|মেহেন্দিগঞ্জ|22.82|90.53;Muladi|মুলাদী|22.91|90.41;Wazirpur|উজিরপুর|22.82|90.25
Barguna|বরগুনা|22.16|90.13:Barguna Sadar|বরগুনা সদর|22.16|90.13;Amtali|আমতলী|22.13|90.23;Bamna|বামনা|22.33|90.10;Betagi|বেতাগী|22.42|90.17;Patharghata|পাথরঘাটা|22.05|89.97;Taltali|তালতলী|21.98|90.08
Bhola|ভোলা|22.69|90.65:Bhola Sadar|ভোলা সদর|22.69|90.65;Burhanuddin|বোরহানউদ্দিন|22.50|90.72;Char Fasson|চরফ্যাশন|22.19|90.76;Daulatkhan|দৌলতখান|22.62|90.78;Lalmohan|লালমোহন|22.34|90.74;Manpura|মনপুরা|22.30|90.98;Tazumuddin|তজুমদ্দিন|22.42|90.85
Jhalokati|ঝালকাঠি|22.64|90.20:Jhalokati Sadar|ঝালকাঠি সদর|22.64|90.20;Kathalia|কাঁঠালিয়া|22.42|90.12;Nalchity|নলছিটি|22.63|90.27;Rajapur|রাজাপুর|22.57|90.14
Patuakhali|পটুয়াখালী|22.36|90.33:Patuakhali Sadar|পটুয়াখালী সদর|22.36|90.33;Bauphal|বাউফল|22.42|90.56;Dashmina|দশমিনা|22.28|90.60;Galachipa|গলাচিপা|22.16|90.43;Kalapara|কলাপাড়া|21.99|90.24;Mirzaganj|মির্জাগঞ্জ|22.36|90.23;Dumki|দুমকি|22.45|90.38;Rangabali|রাঙ্গাবালী|21.92|90.45
Pirojpur|পিরোজপুর|22.58|89.97:Pirojpur Sadar|পিরোজপুর সদর|22.58|89.97;Bhandaria|ভান্ডারিয়া|22.49|90.07;Kawkhali|কাউখালী|22.63|90.07;Mathbaria|মঠবাড়িয়া|22.29|89.96;Nazirpur|নাজিরপুর|22.75|89.97;Nesarabad|নেছারাবাদ|22.74|90.10;Indurkani|ইন্দুরকানী|22.47|89.98
Sylhet|সিলেট|24.90|91.87:Sylhet Sadar|সিলেট সদর|24.90|91.87;Balaganj|বালাগঞ্জ|24.67|91.83;Beanibazar|বিয়ানীবাজার|24.82|92.16;Bishwanath|বিশ্বনাথ|24.81|91.74;Companiganj|কোম্পানীগঞ্জ|25.08|91.75;Fenchuganj|ফেঞ্চুগঞ্জ|24.70|91.94;Golapganj|গোলাপগঞ্জ|24.86|92.02;Gowainghat|গোয়াইনঘাট|25.10|91.97;Jaintiapur|জৈন্তাপুর|25.13|92.12;Kanaighat|কানাইঘাট|25.02|92.26;Osmani Nagar|ওসমানী নগর|24.71|91.75;Zakiganj|জকিগঞ্জ|24.88|92.36;Dakshin Surma|দক্ষিণ সুরমা|24.86|91.87
Moulvibazar|মৌলভীবাজার|24.48|91.77:Moulvibazar Sadar|মৌলভীবাজার সদর|24.48|91.77;Barlekha|বড়লেখা|24.71|92.20;Juri|জুড়ী|24.59|92.12;Kamalganj|কমলগঞ্জ|24.35|91.85;Kulaura|কুলাউড়া|24.52|92.03;Rajnagar|রাজনগর|24.52|91.87;Sreemangal|শ্রীমঙ্গল|24.31|91.73
Habiganj|হবিগঞ্জ|24.38|91.41:Habiganj Sadar|হবিগঞ্জ সদর|24.38|91.41;Ajmiriganj|আজমিরীগঞ্জ|24.55|91.23;Bahubal|বাহুবল|24.35|91.54;Baniachong|বানিয়াচং|24.52|91.36;Chunarughat|চুনারুঘাট|24.21|91.52;Lakhai|লাখাই|24.29|91.21;Madhabpur|মাধবপুর|24.10|91.30;Nabiganj|নবীগঞ্জ|24.56|91.51;Shayestaganj|শায়েস্তাগঞ্জ|24.28|91.45
Sunamganj|সুনামগঞ্জ|25.07|91.40:Sunamganj Sadar|সুনামগঞ্জ সদর|25.07|91.40;Bishwamvarpur|বিশ্বম্ভরপুর|25.10|91.30;Chhatak|ছাতক|25.04|91.67;Derai|দিরাই|24.78|91.35;Dharampasha|ধর্মপাশা|24.91|91.02;Dowarabazar|দোয়ারাবাজার|25.05|91.57;Jagannathpur|জগন্নাথপুর|24.77|91.55;Jamalganj|জামালগঞ্জ|24.99|91.24;Shalla|শাল্লা|24.69|91.27;Shantiganj|শান্তিগঞ্জ|24.95|91.40;Tahirpur|তাহিরপুর|25.09|91.18;Madhyanagar|মধ্যনগর|25.02|91.03
Rangpur|রংপুর|25.75|89.25:Rangpur Sadar|রংপুর সদর|25.75|89.25;Badarganj|বদরগঞ্জ|25.67|89.05;Gangachara|গংগাচড়া|25.85|89.22;Kaunia|কাউনিয়া|25.77|89.42;Mithapukur|মিঠাপুকুর|25.57|89.28;Pirgachha|পীরগাছা|25.66|89.40;Pirganj|পীরগঞ্জ|25.42|89.32;Taraganj|তারাগঞ্জ|25.81|89.03
Dinajpur|দিনাজপুর|25.63|88.64:Dinajpur Sadar|দিনাজপুর সদর|25.63|88.64;Birampur|বিরামপুর|25.39|88.99;Birganj|বীরগঞ্জ|25.86|88.65;Biral|বিরল|25.63|88.55;Bochaganj|বোচাগঞ্জ|25.80|88.46;Chirirbandar|চিরিরবন্দর|25.66|88.78;Fulbari|ফুলবাড়ী|25.50|88.95;Ghoraghat|ঘোড়াঘাট|25.25|89.22;Hakimpur|হাকিমপুর|25.28|89.02;Kaharole|কাহারোল|25.79|88.60;Khansama|খানসামা|25.93|88.73;Nawabganj|নবাবগঞ্জ|25.42|89.08;Parbatipur|পার্বতীপুর|25.65|88.92
Gaibandha|গাইবান্ধা|25.33|89.54:Gaibandha Sadar|গাইবান্ধা সদর|25.33|89.54;Fulchhari|ফুলছড়ি|25.20|89.63;Gobindaganj|গোবিন্দগঞ্জ|25.13|89.39;Palashbari|পলাশবাড়ী|25.28|89.35;Sadullapur|সাদুল্লাপুর|25.38|89.46;Saghata|সাঘাটা|25.10|89.59;Sundarganj|সুন্দরগঞ্জ|25.56|89.51
Kurigram|কুড়িগ্রাম|25.81|89.64:Kurigram Sadar|কুড়িগ্রাম সদর|25.81|89.64;Bhurungamari|ভুরুঙ্গামারী|26.13|89.69;Char Rajibpur|চর রাজিবপুর|25.41|89.71;Chilmari|চিলমারী|25.56|89.68;Phulbari|ফুলবাড়ী|25.95|89.56;Nageshwari|নাগেশ্বরী|25.98|89.70;Rajarhat|রাজারহাট|25.80|89.55;Raomari|রৌমারী|25.56|89.85;Ulipur|উলিপুর|25.66|89.63
Lalmonirhat|লালমনিরহাট|25.91|89.45:Lalmonirhat Sadar|লালমনিরহাট সদর|25.91|89.45;Aditmari|আদিতমারী|25.93|89.36;Hatibandha|হাতীবান্ধা|26.11|89.14;Kaliganj|কালীগঞ্জ|26.00|89.21;Patgram|পাটগ্রাম|26.35|89.02
Nilphamari|নীলফামারী|25.93|88.86:Nilphamari Sadar|নীলফামারী সদর|25.93|88.86;Dimla|ডিমলা|26.13|88.92;Domar|ডোমার|26.10|88.83;Jaldhaka|জলঢাকা|26.02|89.02;Kishoreganj|কিশোরগঞ্জ|25.90|89.02;Saidpur|সৈয়দপুর|25.78|88.90
Panchagarh|পঞ্চগড়|26.33|88.55:Panchagarh Sadar|পঞ্চগড় সদর|26.33|88.55;Atwari|আটোয়ারী|26.30|88.46;Boda|বোদা|26.20|88.55;Debiganj|দেবীগঞ্জ|26.12|88.76;Tetulia|তেঁতুলিয়া|26.49|88.35
Thakurgaon|ঠাকুরগাঁও|26.03|88.46:Thakurgaon Sadar|ঠাকুরগাঁও সদর|26.03|88.46;Baliadangi|বালিয়াডাঙ্গী|26.10|88.28;Haripur|হরিপুর|25.91|88.14;Pirganj|পীরগঞ্জ|25.86|88.36;Ranisankail|রাণীশংকৈল|25.89|88.25`

var (
	districts []District
	upazilas  = map[int64]Upazila{}
	districtN = map[int64]District{}
)

func init() {
	name := func(s string) (en, bn string, lat, lon float64) {
		p := strings.Split(s, "|")
		if len(p) != 4 {
			panic("place table: " + s)
		}
		lat, _ = strconv.ParseFloat(p[2], 64)
		lon, _ = strconv.ParseFloat(p[3], 64)
		return p[0], p[1], lat, lon
	}
	for i, line := range strings.Split(strings.TrimSpace(places), "\n") {
		head, rest, _ := strings.Cut(line, ":")
		d := District{ID: int64(i + 1)}
		d.En, d.Bn, d.Lat, d.Lon = name(head)
		for k, u := range strings.Split(rest, ";") {
			x := Upazila{ID: d.ID*100 + int64(k+1)}
			x.En, x.Bn, x.Lat, x.Lon = name(u)
			d.Upazilas = append(d.Upazilas, x)
			upazilas[x.ID] = x
		}
		districts = append(districts, d)
		districtN[d.ID] = d
	}
}

// sortedDistricts lists the districts by name for menus.
func sortedDistricts(lang string) []District {
	out := slices.Clone(districts)
	slices.SortFunc(out, func(a, b District) int {
		if lang == "bn" {
			return strings.Compare(a.Bn, b.Bn)
		}
		return strings.Compare(a.En, b.En)
	})
	return out
}

func districtName(lang string, id int64) string {
	d := districtN[id]
	if lang == "bn" {
		return d.Bn
	}
	return d.En
}

// placeName writes "Mirpur, Dhaka". An id below 100 is a whole district.
func placeName(lang string, id int64) string {
	if id < 100 {
		return districtName(lang, id)
	}
	u, d := upazilas[id], districtName(lang, id/100)
	n := u.En
	if lang == "bn" {
		n = u.Bn
	}
	if n == "" {
		return d
	}
	return n + ", " + d
}

func point(id int64) (float64, float64, bool) {
	if u, ok := upazilas[id]; ok {
		return u.Lat, u.Lon, true
	}
	d, ok := districtN[id]
	return d.Lat, d.Lon, ok
}

// distance is the straight line between two places in kilometres.
func distance(a, b int64) float64 {
	la1, lo1, ok1 := point(a)
	la2, lo2, ok2 := point(b)
	if !ok1 || !ok2 {
		return 9999
	}
	r := math.Pi / 180
	x := math.Pow(math.Sin((la2-la1)*r/2), 2) + math.Cos(la1*r)*math.Cos(la2*r)*math.Pow(math.Sin((lo2-lo1)*r/2), 2)
	return 6371 * 2 * math.Asin(math.Sqrt(x))
}

// ids reads a stored list such as "101,1801".
func ids(s string) []int64 {
	out := []int64{}
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	return out
}

func joinIDs(l []int64) string {
	p := []string{}
	for _, n := range l {
		p = append(p, strconv.FormatInt(n, 10))
	}
	return strings.Join(p, ",")
}

// covers reports whether a list of areas contains an upazila, directly or through its district.
func covers(areas []int64, place int64) bool {
	return slices.Contains(areas, place) || slices.Contains(areas, place/100)
}

func validArea(id int64) bool {
	if id < 100 {
		_, ok := districtN[id]
		return ok
	}
	_, ok := upazilas[id]
	return ok
}

// placesJSON lists the ids of districts and upazilas for API users.
func placesJSON(w http.ResponseWriter, _ *http.Request) {
	out := []Row{}
	for _, d := range districts {
		us := []Row{}
		for _, u := range d.Upazilas {
			us = append(us, Row{"id": u.ID, "name": u.En, "name_bn": u.Bn, "lat": u.Lat, "lon": u.Lon})
		}
		out = append(out, Row{"id": d.ID, "name": d.En, "name_bn": d.Bn, "upazilas": us})
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_ = json.NewEncoder(w).Encode(Row{"data": out})
}
